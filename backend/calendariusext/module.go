package calendariusext

import (
	"github.com/sneat-co/calendarius/backend/api4calendarius"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/delays4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/extension"
)

var happeningDboFactory = facade4linkage.NewDboFactory(
	func() facade4linkage.SpaceItemDboWithRelatedAndIDs {
		return new(dbo4calendarius.HappeningDbo)
	},
	func() dal4spaceus.SpaceModuleDbo {
		return new(dbo4calendarius.CalendariusSpaceDbo)
	},
)

// Extension configures Calendarius. It also declares calendar entries
// protected on the generic linkage routes: the host must then bind
// facade4calendarius.HappeningRelationshipPolicyBinding in its
// facade4linkage.RelationshipMutationPolicies, or core refuses every generic
// relationship change of a calendar entry (fail closed).
func Extension() extension.Config {
	mustRegister(facade4calendarius.RegisterProtectedHappenings())
	facade4linkage.RegisterDboFactory(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, happeningDboFactory)
	return extension.NewExtension(const4calendarius.ExtensionID,
		extension.RegisterRoutes(api4calendarius.RegisterHttpRoutes),
		extension.RegisterDelays(delays4calendarius.InitDelaying),
	)
}

func mustRegister(err error) {
	if err != nil {
		panic(err)
	}
}
