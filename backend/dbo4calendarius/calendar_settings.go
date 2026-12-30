package dbo4calendarius

import (
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/userus/dal4userus"
)

// PrivateCalendarSettings is server-only. Encrypt the whole bounded envelope
// so a console listing cannot disclose an account, grant or sharing choice.
type PrivateCalendarSettings struct {
	Sealed []byte `firestore:"sealed" json:"sealed"`
}

func NewCalendarSettingsKey(uid string) *record.Key {
	return dal4userus.NewUserExtKey(uid, const4calendarius.ExtensionID)
}
