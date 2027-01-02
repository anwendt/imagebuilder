package vsphere

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/vmware/govmomi/vapi/library"

	providererrors "github.com/anwendt/imagebuilder/pkg/provider/errors"
)

// publishedNamePattern limits promoted names to what the platform uses for
// content library items: lowercase letters, digits, dot, dash, underscore.
var publishedNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// publishedNameConflictReason prefixes the terminal error of a refused rename
// so the core can surface a stable reason in the VMImage condition.
const publishedNameConflictReason = "PublishedNameConflict"

// renamePublishedItem gives the Content Library item of a finished build its
// promoted name (ADR-013). The item is renamed in place: the item id, the
// content and the build marker stay, so consumers that reference the id keep
// working and the bits remain exactly the tested artifact.
//
// It is idempotent (an item that already carries the name is a no-op), refuses
// foreign items (no build marker) and never overwrites: when another item of
// the same library already has the target name the rename is refused.
func (c *govmomiClient) renamePublishedItem(ctx context.Context, itemID, buildID, newName string) error {
	if !publishedNamePattern.MatchString(newName) {
		return providererrors.Terminal(fmt.Errorf("PublishedNameInvalid: %q is not a valid content library item name", newName))
	}
	if itemID == "" {
		return providererrors.Terminal(fmt.Errorf("PublishedNameNotApplicable: build %s has no published content library item", buildID))
	}
	restClient, err := c.restClient(ctx)
	if err != nil {
		return err
	}
	manager := library.NewManager(restClient)
	item, err := manager.GetLibraryItem(ctx, itemID)
	if err != nil {
		if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return providererrors.Terminal(fmt.Errorf("PublishedItemMissing: content library item %q no longer exists", itemID))
		}
		return fmt.Errorf("read content library item %q: %w", itemID, err)
	}
	if !ownsLibraryItem(item, buildID) {
		return providererrors.Terminal(fmt.Errorf("content library item %q does not carry the marker of build %s; it is left untouched", itemID, buildID))
	}
	if item.Name == newName {
		return nil
	}
	ids, err := manager.FindLibraryItems(ctx, library.FindItem{LibraryID: item.LibraryID, Name: newName})
	if err != nil {
		return fmt.Errorf("look up content library item %q: %w", newName, err)
	}
	for _, id := range ids {
		if id != itemID {
			return providererrors.Terminal(fmt.Errorf("%s: content library item %q already exists (id %s); the provider never overwrites items", publishedNameConflictReason, newName, id))
		}
	}
	update := *item
	update.Name = newName
	if err := manager.UpdateLibraryItem(ctx, &update); err != nil {
		return fmt.Errorf("rename content library item %q to %q: %w", itemID, newName, err)
	}
	return nil
}

// promoteDone renames the published item of a finished build and returns the
// Done state carrying the new name.
func (c *govmomiClient) promoteDone(ctx context.Context, input vsphereRemoteBuildInput, ref vsphereRemoteOperationRef) (*vsphereRemoteBuildState, error) {
	if !c.cfg.publishToLibrary {
		return nil, providererrors.Terminal(fmt.Errorf("PublishedNameNotApplicable: this provider config does not publish to a content library"))
	}
	if err := c.renamePublishedItem(ctx, ref.ImageRef, ref.BuildID, input.PublishedName); err != nil {
		return nil, err
	}
	state, err := c.doneState(input, ref)
	if err != nil {
		return nil, err
	}
	state.Image.Name = input.PublishedName
	state.Message = fmt.Sprintf("vSphere content library item renamed to %q (item id unchanged)", input.PublishedName)
	return state, nil
}
