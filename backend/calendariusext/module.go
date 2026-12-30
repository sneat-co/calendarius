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

// Extension configures Calendarius. Calendar entries are protected on the
// generic linkage routes as soon as facade4calendarius is loaded (it is,
// through the routes): the host must bind
// facade4calendarius.HappeningRelationshipPolicyBinding in its
// facade4linkage.RelationshipMutationPolicies, or core refuses every generic
// relationship change of a calendar entry (fail closed).
func Extension() extension.Config {
	return WithCalendarConnections(facade4calendarius.CalendarConnections{})
}

// WithCalendarConnections installs host-supplied credentials once at startup.
func WithCalendarConnections(c facade4calendarius.CalendarConnections) extension.Config {
	bindCalendarQueue(c)
	facade4linkage.RegisterDboFactory(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, happeningDboFactory)
	return extension.NewExtension(const4calendarius.ExtensionID,
		extension.RegisterRoutes(api4calendarius.RegisterHttpRoutes),
		extension.RegisterRoutes(api4calendarius.RegisterCalendarRoutes(c)),
		extension.RegisterDelays(delays4calendarius.InitDelaying),
		extension.RegisterDelays(delays4calendarius.CalendarQueue(c.DeliverGoogle)),
	)
}

func bindCalendarQueue(c facade4calendarius.CalendarConnections) {
	if c.Google != nil {
		c.Google.Enqueue = delays4calendarius.EnqueueCalendar
	}
}
