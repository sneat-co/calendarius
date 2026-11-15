package facade4calendarius

import (
	"strings"
	"time"

	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

func CreateCancellation(uid, reason string) dbo4calendarius.Cancellation {
	return dbo4calendarius.Cancellation{
		At:     time.Now(),
		By:     dbmodels.ByUser{UID: uid},
		Reason: strings.TrimSpace(reason),
	}
}

// CreateSystemCancellation is a cancellation made by an extension rather than
// a person: by = {uid: <extension ID>, title: <its display title>}. User IDs
// are random, so an extension ID cannot clash with one.
func CreateSystemCancellation(ext dal4calendarius.ManagingExtension, reason string) dbo4calendarius.Cancellation {
	return dbo4calendarius.Cancellation{
		At:     time.Now(),
		By:     dbmodels.ByUser{UID: string(ext.ID), Title: ext.Title},
		Reason: strings.TrimSpace(reason),
	}
}
