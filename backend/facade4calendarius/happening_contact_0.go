package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
)

func getHappeningContactRecords(ctx context.Context, tx dal.ReadwriteTransaction, request *dto4calendarius.HappeningContactsRequest, params *dal4calendarius.HappeningWorkerParams) (contacts []record.Record, err error) {
	return getHappeningContactRecordsAllowingMissing(ctx, tx, request, params, nil)
}

// getHappeningContactRecordsAllowingMissing is getHappeningContactRecords
// where a contact for which mayBeMissing is true need not exist.
func getHappeningContactRecordsAllowingMissing(ctx context.Context, tx dal.ReadwriteTransaction, request *dto4calendarius.HappeningContactsRequest, params *dal4calendarius.HappeningWorkerParams, mayBeMissing func(contactID string) bool) (contacts []record.Record, err error) {
	records := make([]record.Record, 0, len(request.Contacts)+2)
	records = append(records, params.Happening.Record)
	records = append(records, params.SpaceModuleEntry.Record)

	for _, contactRef := range request.Contacts {
		if contactRef.SpaceID == "" {
			contactRef.SpaceID = request.SpaceID
		}
		contact := dal4contactus.NewContactRecord(contactRef.SpaceID, contactRef.ID)
		contacts = append(contacts, contact)
		records = append(records, contact)
	}
	if err = tx.GetMulti(ctx, records); err != nil {
		return contacts, fmt.Errorf("failed to get records: %w", err)
	}
	if err = params.SpaceModuleEntry.Record.Error(); err != nil {
		if !record.IsNotFound(err) && !errors.Is(err, record.ErrNoError) {
			return contacts, fmt.Errorf("failed to get contactus team record: %w", err)
		}
	}
	// The happening exists either as its own record (always for "single";
	// also for materialized "recurring") or as a recurring brief on the
	// calendarius space module document. A fresh space that only ever had
	// single happenings has no module document at all - that must not fail.
	if !params.Happening.Record.Exists() && !params.SpaceModuleEntry.Record.Exists() {
		return contacts, fmt.Errorf("happening not found: %w", params.Happening.Record.Error())
	}
	for i, contact := range contacts {
		if !contact.Exists() && (mayBeMissing == nil || !mayBeMissing(request.Contacts[i].ID)) {
			return contacts, fmt.Errorf("contact not found: %w", contact.Error())
		}
	}
	return
}
