package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/contactus/backend/dal4contactus"
)

func getHappeningContactRecords(ctx context.Context, tx dal.ReadwriteTransaction, request *dto4calendarius.HappeningContactsRequest, params *dal4calendarius.HappeningWorkerParams) (contacts []dal4contactus.ContactEntry, err error) {
	records := make([]dal.Record, 0, len(request.Contacts)+2)
	records = append(records, params.Happening.Record)
	records = append(records, params.SpaceModuleEntry.Record)

	for _, contactRef := range request.Contacts {
		if contactRef.SpaceID == "" {
			contactRef.SpaceID = request.SpaceID
		}
		contact := dal4contactus.NewContactEntry(contactRef.SpaceID, contactRef.ID)
		contacts = append(contacts, contact)
		records = append(records, contact.Record)
	}
	if err = tx.GetMulti(ctx, records); err != nil {
		return contacts, fmt.Errorf("failed to get records: %w", err)
	}
	if err = params.SpaceModuleEntry.Record.Error(); err != nil {
		if !dal.IsNotFound(err) && !errors.Is(err, dal.ErrNoError) {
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
	for _, contact := range contacts {
		if !contact.Record.Exists() {
			return contacts, fmt.Errorf("contact not found: %w", contact.Record.Error())
		}
	}
	return
}
