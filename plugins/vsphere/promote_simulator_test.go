package vsphere

import (
	"context"
	"testing"

	"github.com/vmware/govmomi/vapi/library"
	_ "github.com/vmware/govmomi/vapi/simulator"
)

// ADR-013: promotion renames the content library item in place.
func TestRenamePublishedItemWithSimulator(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	ctx := context.Background()
	rc, err := c.restClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m := library.NewManager(rc)
	_, ds, err := c.resolveDatastore(ctx, "DC0", "LocalDS_0")
	if err != nil {
		t.Fatal(err)
	}
	libID, err := m.CreateLibrary(ctx, library.Library{Name: "golden", Type: "LOCAL", Storage: []library.StorageBacking{{DatastoreID: ds.Reference().Value, Type: "DATASTORE"}}})
	if err != nil {
		t.Fatal(err)
	}
	mine := "Golden\nimagebuilder build b-1"
	foreign := "something else"
	build := "ubuntu-2604-base-v1-4-0-b00088-vsphere"
	release := "ubuntu-2604-base-v1-4-0-vsphere"
	mineID, err := m.CreateLibraryItem(ctx, library.Item{Name: build, Type: "ovf", LibraryID: libID, Description: &mine})
	if err != nil {
		t.Fatal(err)
	}
	foreignID, err := m.CreateLibraryItem(ctx, library.Item{Name: "foreign", Type: "ovf", LibraryID: libID, Description: &foreign})
	if err != nil {
		t.Fatal(err)
	}
	takenID, err := m.CreateLibraryItem(ctx, library.Item{Name: "taken", Type: "ovf", LibraryID: libID, Description: &foreign})
	if err != nil {
		t.Fatal(err)
	}

	assertErrContains(t, c.renamePublishedItem(ctx, mineID, "b-1", "Not Valid"), "PublishedNameInvalid")
	assertErrContains(t, c.renamePublishedItem(ctx, foreignID, "b-1", release), "left untouched")
	assertErrContains(t, c.renamePublishedItem(ctx, mineID, "b-1", "taken"), "PublishedNameConflict")
	assertErrContains(t, c.renamePublishedItem(ctx, "", "b-1", release), "PublishedNameNotApplicable")
	assertErrContains(t, c.renamePublishedItem(ctx, "no-such-item", "b-1", release), "PublishedItemMissing")
	if item, _ := m.GetLibraryItem(ctx, mineID); item == nil || item.Name != build {
		t.Fatalf("refused renames must not change the item: %+v", item)
	}
	if item, _ := m.GetLibraryItem(ctx, takenID); item == nil || item.Name != "taken" {
		t.Fatal("the existing item must not be overwritten")
	}

	if err := c.renamePublishedItem(ctx, mineID, "b-1", release); err != nil {
		t.Fatalf("rename: %v", err)
	}
	item, err := m.GetLibraryItem(ctx, mineID)
	if err != nil {
		t.Fatalf("item id must stay valid: %v", err)
	}
	if item.Name != release || item.ID != mineID {
		t.Fatalf("item = %q (%s), want %q (%s)", item.Name, item.ID, release, mineID)
	}
	if item.Description == nil || *item.Description != mine {
		t.Fatal("the build marker must survive the rename")
	}
	// Idempotent, and the marker still lets ADR-012 deletion find it by id.
	if err := c.renamePublishedItem(ctx, mineID, "b-1", release); err != nil {
		t.Fatalf("second rename must be a no-op: %v", err)
	}
	if err := c.deleteOwnedLibraryItem(ctx, mineID, "b-1"); err != nil {
		t.Fatalf("delete after rename: %v", err)
	}
	if _, err := m.GetLibraryItem(ctx, mineID); err == nil {
		t.Fatal("renamed item must be deletable by id")
	}
}

func TestReconcileRemoteBuildPromotesFinishedBuildWithSimulator(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	ctx := context.Background()
	rc, err := c.restClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m := library.NewManager(rc)
	_, ds, err := c.resolveDatastore(ctx, "DC0", "LocalDS_0")
	if err != nil {
		t.Fatal(err)
	}
	libID, err := m.CreateLibrary(ctx, library.Library{Name: "golden", Type: "LOCAL", Storage: []library.StorageBacking{{DatastoreID: ds.Reference().Value, Type: "DATASTORE"}}})
	if err != nil {
		t.Fatal(err)
	}
	desc := "imagebuilder build b-2"
	itemID, err := m.CreateLibraryItem(ctx, library.Item{Name: "img-b00001", Type: "ovf", LibraryID: libID, Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	c.cfg.publishToLibrary = true
	c.cfg.contentLibrary = "golden"
	ref := vsphereRemoteOperationRef{BuildID: "b-2", ImageRef: itemID, VerifyBoot: verifyBootPassed}
	input := vsphereRemoteBuildInput{BuildID: "b-2", ImageName: "img-b00001", OperationRef: ref.String(), PublishedName: "img-v1-0-0"}
	state, err := c.ReconcileRemoteBuild(ctx, input)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if !state.Done || state.Image == nil || state.Image.Name != "img-v1-0-0" || state.Image.ID != itemID {
		t.Fatalf("state = %+v image = %+v", state, state.Image)
	}
	// A build whose verify boot is still pending must not be promoted.
	pending := ref
	pending.VerifyBoot = verifyBootPending
	input.OperationRef = pending.String()
	_, err = c.ReconcileRemoteBuild(ctx, input)
	assertErrContains(t, err, "PublishedNameNotApplicable")
}
