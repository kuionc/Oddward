// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func TestClaimOpeningOncePerVersion(t *testing.T) {
	ctx := t.Context()
	db := dbtest.Open(t)
	first, err := ClaimOpening(ctx, db, "1.2.3")
	if err != nil || !first {
		t.Fatalf("first claim = %t, %v", first, err)
	}
	second, err := ClaimOpening(ctx, db, "1.2.3")
	if err != nil || second {
		t.Fatalf("second claim = %t, %v", second, err)
	}
	next, err := ClaimOpening(ctx, db, "1.2.4")
	if err != nil || !next {
		t.Fatalf("next version claim = %t, %v", next, err)
	}
}
