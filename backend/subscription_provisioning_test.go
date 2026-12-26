package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSubscriptionProvisioningOnBlueprintGrant(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	store, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	acc1 := store.RegisterAccount("dev-sub-1", "Phone1", "android")
	acc2 := store.RegisterAccount("dev-sub-2", "Phone2", "android")

	// Trial accounts are not paying and must not appear in ActiveSubUUIDs.
	if got := store.ActiveSubUUIDs(now); len(got) != 0 {
		t.Fatalf("expected 0 active UUIDs for trial accounts, got %v", got)
	}

	// Grant PLUS to acc1 and SOLO to acc2.
	rec1, _, err := store.ApplyPlanGrantForOrder("bp_ord_1", acc1.Key, 3, "PLUS", now)
	if err != nil {
		t.Fatal(err)
	}
	rec2, _, err := store.ApplyPlanGrantForOrder("bp_ord_2", acc2.Key, 1, "SOLO", now)
	if err != nil {
		t.Fatal(err)
	}

	a1, _ := store.GetAccount(acc1.Key, "", "", "")
	a2, _ := store.GetAccount(acc2.Key, "", "", "")
	if a1.SubUUID == "" || a1.SubToken == "" || a2.SubUUID == "" || a2.SubToken == "" {
		t.Fatalf("expected SubUUID and SubToken allocated on grant: a1=%q/%q a2=%q/%q", a1.SubUUID, a1.SubToken, a2.SubUUID, a2.SubToken)
	}
	if a1.SubUUID == a2.SubUUID || a1.SubToken == a2.SubToken {
		t.Fatal("expected distinct per-customer SubUUID and SubToken")
	}

	// Both appear in ActiveSubUUIDs while active.
	active := store.ActiveSubUUIDs(now.Add(time.Hour))
	if len(active) != 2 {
		t.Fatalf("expected 2 active UUIDs, got %d (%v)", len(active), active)
	}

	// EnsureSubscription recognizes Blueprint-fulfilled accounts as paying.
	ensured, err := store.EnsureSubscription(acc1.Key, false, now.Add(time.Hour))
	if err != nil || ensured.SubUUID != a1.SubUUID {
		t.Fatalf("EnsureSubscription failed: err=%v uuid=%q", err, ensured.SubUUID)
	}

	// Renewal/upgrade preserves existing SubUUID and SubToken.
	if _, _, err := store.ApplyPlanGrantForOrder("bp_ord_3", acc1.Key, 5, "FAMILY", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a1After, _ := store.GetAccount(acc1.Key, "", "", "")
	if a1After.SubUUID != a1.SubUUID || a1After.SubToken != a1.SubToken {
		t.Fatalf("renewal rotated existing SubUUID/SubToken unexpectedly")
	}

	// After expiry, UUIDs are excluded from ActiveSubUUIDs (node revocation).
	afterExpiry := rec1.ExpiresAt.Add(60 * 24 * time.Hour)
	if afterExpiry.Before(rec2.ExpiresAt) {
		afterExpiry = rec2.ExpiresAt.Add(time.Hour)
	}
	if got := store.ActiveSubUUIDs(afterExpiry); len(got) != 0 {
		t.Fatalf("expected 0 active UUIDs after expiry, got %v", got)
	}
}

func TestSubscriptionProvisioningRollbackOnPersistFailure(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	store, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	acc := store.RegisterAccount("dev-sub-rb", "Phone", "android")
	blockDir := filepath.Join(dir, "block-state-dir")
	if err := os.MkdirAll(blockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store.filePath = blockDir

	if _, _, err := store.ApplyPlanGrantForOrder("bp_ord_rb", acc.Key, 3, "PLUS", time.Now().UTC()); err == nil {
		t.Fatal("expected persist failure error")
	}
	after, _ := store.GetAccount(acc.Key, "", "", "")
	if after.SubUUID != "" || after.SubToken != "" || after.PaidDeviceLimit != 0 {
		t.Fatalf("expected full rollback on persist failure, got uuid=%q token=%q limit=%d", after.SubUUID, after.SubToken, after.PaidDeviceLimit)
	}
}
