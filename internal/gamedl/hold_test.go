// SPDX-License-Identifier: GPL-3.0-or-later
package gamedl_test

import "testing"

func TestNetworkPauseHoldsTransfersUntilResume(t *testing.T) {
	e, task, events := admissionFixture(t)
	if err := e.SetConcurrencyLimits(1, 1); err != nil {
		t.Fatal(err)
	}
	e.SetNetworkPaused(true)
	runAdmissions(t, e, task)
	noAdmission(t, events)
	e.SetNetworkPaused(false)
	first := nextAdmission(t, events)
	e.SetNetworkPaused(true)
	close(first.release)
	noAdmission(t, events)
	// 已放行的请求可以完成，之后由清理逻辑取消仍在等待的任务。
}
