package state

import "testing"

func TestCheckInAuthFailureNeedsRelink(t *testing.T) {
	var model Model
	model.CheckIn.Linked = true
	model.CheckIn.StatusToken = 2
	model.CheckIn.Token[CheckGame] = 2
	for _, event := range []Event{
		{Kind: CheckInStatusFailed, Check: CheckInPayload{Fail: CheckInFailureAuth}},
		{Kind: CheckInSigned, Check: CheckInPayload{Kind: CheckGame, Failure: [CheckInKinds]CheckInFailure{CheckGame: CheckInFailureAuth}}},
	} {
		event.Token = 1
		stale, _, _ := ReduceCheckIn(model, event)
		event.Token = 2
		current, _, _ := ReduceCheckIn(model, event)
		if stale.CheckIn.NeedsRelink || !current.CheckIn.NeedsRelink {
			t.Errorf("认证失败状态错误：%v", event.Kind)
		}
	}
}
