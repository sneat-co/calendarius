package calendariusext

import (
	"github.com/sneat-co/calendarius/backend/api4calendarius"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/delays4calendarius"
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

func Extension() extension.Config {
	facade4linkage.RegisterDboFactory(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, happeningDboFactory)
	return extension.NewExtension(const4calendarius.ExtensionID,
		extension.RegisterRoutes(api4calendarius.RegisterHttpRoutes),
		extension.RegisterDelays(delays4calendarius.InitDelaying),
	)
}
