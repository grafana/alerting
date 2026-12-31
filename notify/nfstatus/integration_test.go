package nfstatus

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/featurecontrol"
	"github.com/prometheus/alertmanager/nflog"
	"github.com/prometheus/alertmanager/nflog/nflogpb"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/promslog"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	alertingModels "github.com/grafana/alerting/models"
	"github.com/grafana/alerting/receivers"

	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/assert"
)

type fakeNotifier struct {
	retry bool
	err   error
}

func (f *fakeNotifier) Notify(ctx context.Context, _ ...*types.Alert) (NotifyInfo, bool, error) {
	time.Sleep(10 * time.Millisecond)
	var info NotifyInfo
	if extraData, ok := ctx.Value(receivers.ExtraDataKey).([]json.RawMessage); ok {
		info.ExtraData = extraData
	}
	return info, f.retry, f.err
}

type fakeResolvedSender struct {
	sendResolved bool
}

func (f *fakeResolvedSender) SendResolved() bool {
	return f.sendResolved
}

func TestIntegration(t *testing.T) {
	notifier := &fakeNotifier{}
	rs := &fakeResolvedSender{}
	integration := NewIntegration(notifier, rs, "foo", 42, "bar", nil, log.NewNopLogger())

	// Check wrapped functions work as expected.
	assert.Equal(t, "foo", integration.Name())
	assert.Equal(t, 42, integration.Index())
	rs.sendResolved = false
	assert.Equal(t, false, integration.SendResolved())
	rs.sendResolved = true
	assert.Equal(t, true, integration.SendResolved())

	// Check that status is empty if no notifications have happened.
	lastAttempt, lastDuration, lastError := integration.GetReport()
	assert.Equal(t, time.Time{}, lastAttempt)
	assert.Equal(t, model.Duration(0), lastDuration)
	assert.Equal(t, nil, lastError)

	// Check that status is collected on successful notification.
	notifier.retry = false
	notifier.err = nil
	retry, err := integration.Notify(context.Background())
	assert.Equal(t, notifier.retry, retry)
	assert.NoError(t, notifier.err, err)
	lastAttempt, lastDuration, lastError = integration.GetReport()
	assert.NotEqual(t, time.Time{}, lastAttempt)
	assert.NotEqual(t, model.Duration(0), lastDuration)
	assert.Equal(t, nil, lastError)

	// Check retry is propagated correctly.
	notifier.retry = true
	notifier.err = nil
	retry, err = integration.Notify(context.Background())
	assert.Equal(t, notifier.retry, retry)
	assert.Equal(t, notifier.err, err)

	// Check errors are propagated, and returned in the status.
	notifier.retry = false
	notifier.err = errors.New("An error")
	retry, err = integration.Notify(context.Background())
	assert.Equal(t, notifier.retry, retry)
	assert.Equal(t, notifier.err, err)
	lastAttempt, lastDuration, lastError = integration.GetReport()
	assert.NotEqual(t, time.Time{}, lastAttempt)
	assert.NotEqual(t, model.Duration(0), lastDuration)
	assert.Equal(t, "An error", lastError.Error())
}

type mockNotificationHistorian struct {
	mock.Mock
}

func (m *mockNotificationHistorian) Record(ctx context.Context, nhe NotificationHistoryEntry) {
	m.Called(ctx, nhe)
}

func TestIntegrationWithNotificationHistorian(t *testing.T) {
	saveLastUUID := newUUID
	newUUID = func() string { return "my-uuid" }
	defer func() {
		newUUID = saveLastUUID
	}()

	notifier := &fakeNotifier{retry: true, err: errors.New("notification error")}
	notificationHistorian := &mockNotificationHistorian{}
	integration := NewIntegration(notifier, &fakeResolvedSender{}, "foo", 42, "bar", notificationHistorian, log.NewNopLogger())
	alerts := []*types.Alert{
		{
			Alert: model.Alert{
				Labels:       model.LabelSet{"alertname": "Alert1", alertingModels.RuleUIDLabel: "testRuleUID"},
				Annotations:  model.LabelSet{"foo": "bar"},
				StartsAt:     time.Now(),
				EndsAt:       time.Now().Add(5 * time.Minute),
				GeneratorURL: "http://localhost/test",
			},
		},
	}

	testReceiverName := "testReceiverName"
	testGroupLabels := model.LabelSet{"key1": "value1"}
	testPipelineTime := time.Date(2025, time.July, 15, 16, 55, 0, 0, time.UTC)
	ctx := notify.WithReceiverName(context.Background(), testReceiverName)
	ctx = notify.WithGroupLabels(ctx, testGroupLabels)
	ctx = notify.WithNow(ctx, testPipelineTime)
	ctx = notify.WithGroupKey(ctx, "testGroupKey")

	// Add extra data.
	ctx = context.WithValue(ctx, receivers.ExtraDataKey, []json.RawMessage{
		json.RawMessage([]byte(`{"foo":"bar"}`)),
	})

	notificationHistorian.On("Record", mock.Anything, mock.Anything).Once()

	_, err := integration.Notify(ctx, alerts...)
	assert.Error(t, err)
	assert.Eventually(t, func() bool {
		// use a separate testing.T instance to avoid failing the main test
		return notificationHistorian.AssertExpectations(&testing.T{})
	}, 1*time.Second, 10*time.Millisecond)

	actual := notificationHistorian.Calls[0].Arguments.Get(1).(NotificationHistoryEntry)
	actual.Duration = 0 // Zero out duration to make comparison easier.
	expected := NotificationHistoryEntry{
		UUID: "my-uuid",
		Alerts: []NotificationHistoryAlert{{
			Alert:     alerts[0],
			ExtraData: json.RawMessage([]byte(`{"foo":"bar"}`)),
		}},
		GroupKey:        "testGroupKey",
		Retry:           notifier.retry,
		NotificationErr: notifier.err,
		Duration:        0,
		ReceiverName:    testReceiverName,
		IntegrationName: "foo",
		IntegrationIdx:  42,
		GroupLabels:     testGroupLabels,
		PipelineTime:    testPipelineTime,
	}
	assert.Equal(t, expected, actual)
}

type notifierFunc func(context.Context, ...*types.Alert) (NotifyInfo, bool, error)

func (f notifierFunc) Notify(ctx context.Context, alerts ...*types.Alert) (NotifyInfo, bool, error) {
	return f(ctx, alerts...)
}

func TestIntegrationRecordsDispatchReasonOnEachAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deliveryErr := errors.New("temporary delivery error")
		notifyCalls := 0
		notifier := notifierFunc(func(context.Context, ...*types.Alert) (NotifyInfo, bool, error) {
			notifyCalls++
			if notifyCalls == 1 {
				return NotifyInfo{}, true, deliveryErr
			}
			return NotifyInfo{}, false, nil
		})
		historian := &mockNotificationHistorian{}
		historian.On("Record", mock.Anything, mock.Anything).Twice()
		integration := NewIntegration(notifier, &fakeResolvedSender{}, "integration", 0, "receiver", historian, log.NewNopLogger()).Integration()
		receiver := &nflogpb.Receiver{GroupName: "receiver", Integration: "integration"}
		notificationLog, err := nflog.New(nflog.Options{Retention: 24 * time.Hour})
		require.NoError(t, err)
		pipeline := notify.MultiStage{
			notify.NewDedupStage(integration, notificationLog, receiver),
			notify.NewRetryStage(integration, receiver.GroupName, notify.NewMetrics(prometheus.NewRegistry(), featurecontrol.NoopFlags{})),
			notify.NewSetNotifiesStage(notificationLog, receiver),
		}
		logger := promslog.NewNopLogger()
		pipelineTime := time.Now()
		labels := model.LabelSet{"alertname": "Alert1"}
		alert := &types.Alert{Alert: model.Alert{Labels: labels, StartsAt: pipelineTime}}
		ctx := notify.WithReceiverName(t.Context(), receiver.GroupName)
		ctx = notify.WithGroupLabels(ctx, labels)
		ctx = notify.WithGroupKey(ctx, "group")
		ctx = notify.WithRepeatInterval(ctx, time.Hour)

		_, _, err = pipeline.Exec(notify.WithNow(ctx, pipelineTime), logger, alert)
		require.NoError(t, err)
		synctest.Wait()

		require.Len(t, historian.Calls, 2)
		first := historian.Calls[0].Arguments.Get(1).(NotificationHistoryEntry)
		second := historian.Calls[1].Arguments.Get(1).(NotificationHistoryEntry)
		if !first.Retry {
			first, second = second, first
		}
		assert.NotEqual(t, first.UUID, second.UUID)
		assert.True(t, first.Retry)
		assert.ErrorIs(t, first.NotificationErr, deliveryErr)
		assert.False(t, second.Retry)
		assert.NoError(t, second.NotificationErr)
		for _, attempt := range []NotificationHistoryEntry{first, second} {
			assert.Equal(t, "first notification", attempt.NotificationReason)
			assert.Equal(t, pipelineTime, attempt.PipelineTime)
		}

		suppressed, alerts, err := pipeline.Exec(notify.WithNow(ctx, time.Now()), logger, alert)
		require.NoError(t, err)
		require.Empty(t, alerts)
		reason, ok := notify.NotificationReason(suppressed)
		assert.True(t, ok)
		assert.Equal(t, notify.ReasonDoNotNotify, reason)
		synctest.Wait()
		assert.Len(t, historian.Calls, 2)
	})
}

func TestIntegrationSkipsHistorianForTestNotification(t *testing.T) {
	notifier := &fakeNotifier{}
	notificationHistorian := &mockNotificationHistorian{}
	integration := NewIntegration(notifier, &fakeResolvedSender{}, "foo", 42, "bar", notificationHistorian, log.NewNopLogger())

	ctx := notify.WithReceiverName(context.Background(), "testReceiver")
	ctx = notify.WithGroupLabels(ctx, model.LabelSet{"key": "value"})
	ctx = notify.WithGroupKey(ctx, "testGroupKey")
	ctx = context.WithValue(ctx, TestNotificationKey, true)

	_, err := integration.Notify(ctx)
	assert.NoError(t, err)

	// Give the goroutine time to run (or not).
	time.Sleep(100 * time.Millisecond)
	notificationHistorian.AssertNotCalled(t, "Record", mock.Anything, mock.Anything)
}

func TestNotificationHistoryEntry_Validate(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name              string
		entry             NotificationHistoryEntry
		wantErr           bool
		expectedErrSubstr []string
	}{
		{
			name: "valid entry passes validation",
			entry: NotificationHistoryEntry{
				UUID:         "test-uuid",
				ReceiverName: "test-receiver",
				GroupLabels:  model.LabelSet{"foo": "bar"},
				PipelineTime: now,
				GroupKey:     "test-group-key",
			},
			wantErr: false,
		},
		{
			name: "empty group labels is valid",
			entry: NotificationHistoryEntry{
				UUID:         "test-uuid",
				ReceiverName: "test-receiver",
				GroupLabels:  model.LabelSet{},
				PipelineTime: now,
				GroupKey:     "test-group-key",
			},
			wantErr: false,
		},
		{
			name: "missing UUID",
			entry: NotificationHistoryEntry{
				UUID:         "",
				ReceiverName: "test-receiver",
				GroupLabels:  model.LabelSet{"foo": "bar"},
				PipelineTime: now,
				GroupKey:     "test-group-key",
			},
			wantErr:           true,
			expectedErrSubstr: []string{"missing UUID"},
		},
		{
			name: "missing receiver name",
			entry: NotificationHistoryEntry{
				UUID:         "test-uuid",
				ReceiverName: "",
				GroupLabels:  model.LabelSet{"foo": "bar"},
				PipelineTime: now,
				GroupKey:     "test-group-key",
			},
			wantErr:           true,
			expectedErrSubstr: []string{"missing receiver name"},
		},
		{
			name: "missing group labels",
			entry: NotificationHistoryEntry{
				UUID:         "test-uuid",
				ReceiverName: "test-receiver",
				GroupLabels:  nil,
				PipelineTime: now,
				GroupKey:     "test-group-key",
			},
			wantErr:           true,
			expectedErrSubstr: []string{"missing group labels"},
		},
		{
			name: "missing pipeline time",
			entry: NotificationHistoryEntry{
				UUID:         "test-uuid",
				ReceiverName: "test-receiver",
				GroupLabels:  model.LabelSet{"foo": "bar"},
				PipelineTime: time.Time{},
				GroupKey:     "test-group-key",
			},
			wantErr:           true,
			expectedErrSubstr: []string{"missing pipeline time"},
		},
		{
			name: "missing group key",
			entry: NotificationHistoryEntry{
				UUID:         "test-uuid",
				ReceiverName: "test-receiver",
				GroupLabels:  model.LabelSet{"foo": "bar"},
				PipelineTime: now,
				GroupKey:     "",
			},
			wantErr:           true,
			expectedErrSubstr: []string{"missing group key"},
		},
		{
			name: "multiple validation errors are joined",
			entry: NotificationHistoryEntry{
				UUID:         "",
				ReceiverName: "",
				GroupLabels:  nil,
				PipelineTime: time.Time{},
				GroupKey:     "",
			},
			wantErr: true,
			expectedErrSubstr: []string{
				"missing UUID",
				"missing receiver name",
				"missing group labels",
				"missing pipeline time",
				"missing group key",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.entry.Validate()

			if tt.wantErr {
				assert.Error(t, err)
				for _, substr := range tt.expectedErrSubstr {
					assert.Contains(t, err.Error(), substr)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
