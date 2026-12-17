package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type eventEdgeMockTx struct {
	dal.ReadwriteTransaction
	failGet       func(key *dalrecord.Key) error
	mockGetRecord func(record dalrecord.Record) (bool, error)
	failSet       func(record dalrecord.Record) error
	failInsert    func(record dalrecord.Record) error
}

func (tx eventEdgeMockTx) Get(ctx context.Context, record dalrecord.Record) error {
	if tx.mockGetRecord != nil {
		if handled, err := tx.mockGetRecord(record); handled {
			return err
		}
	}
	if tx.failGet != nil {
		if err := tx.failGet(record.Key()); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Get(ctx, record)
}

func (tx eventEdgeMockTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if err := tx.ReadwriteTransaction.GetMulti(ctx, records); err != nil {
		return err
	}
	for _, record := range records {
		if tx.mockGetRecord != nil {
			if handled, err := tx.mockGetRecord(record); handled {
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (tx eventEdgeMockTx) Set(ctx context.Context, record dalrecord.Record) error {
	if tx.failSet != nil {
		if err := tx.failSet(record); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Set(ctx, record)
}

func (tx eventEdgeMockTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	if tx.failInsert != nil {
		if err := tx.failInsert(record); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Insert(ctx, record, opts...)
}

type eventEdgeMockDB struct {
	dal.DB
	txWrapper func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
}

func (m eventEdgeMockDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrapped := tx
		if m.txWrapper != nil {
			wrapped = m.txWrapper(tx)
		}
		return f(ctx, wrapped)
	}, options...)
}

func newEventEdgeHarness(t *testing.T) *productionEventProviderHarness {
	t.Helper()
	return newProductionEventProviderHarness(t)
}

func TestEventHappeningsFacade_New_NilDB(t *testing.T) {
	assert.Panics(t, func() {
		NewEventHappeningsFacade(nil)
	})
}

func TestEventHappenings_Helpers(t *testing.T) {
	assert.Nil(t, mapEventFacadeError(nil))
	unauthErr := mapEventFacadeError(facade.ErrUnauthorized)
	assert.ErrorIs(t, unauthErr, contract4calendarius.ErrEventHappeningUnauthorized)
	unauthErr2 := mapEventFacadeError(facade.ErrUnauthenticated)
	assert.ErrorIs(t, unauthErr2, contract4calendarius.ErrEventHappeningUnauthorized)
	otherErr := errors.New("other error")
	assert.Equal(t, otherErr, mapEventFacadeError(otherErr))

	assert.Equal(t, contract4calendarius.ErrEventHappeningVersionConflict, mapHierarchyAttachmentError(facade4linkage.ErrHierarchyVersionConflict))
	assert.Equal(t, contract4calendarius.ErrEventHappeningHierarchyCorrupt, mapHierarchyAttachmentError(facade4linkage.ErrHierarchyCorrupt))
	assert.Equal(t, contract4calendarius.ErrEventHappeningHierarchyConflict, mapHierarchyAttachmentError(facade4linkage.ErrHierarchyAlreadyAttached))
	assert.Equal(t, contract4calendarius.ErrEventHappeningHierarchyConflict, mapHierarchyAttachmentError(facade4linkage.ErrHierarchyCycle))
	assert.Equal(t, contract4calendarius.ErrEventHappeningHierarchyConflict, mapHierarchyAttachmentError(facade4linkage.ErrHierarchyReplayConflict))
	assert.Equal(t, otherErr, mapHierarchyAttachmentError(otherErr))
}

func TestEventHappenings_ValidationGuards(t *testing.T) {
	h := newEventEdgeHarness(t)
	ctx := context.Background()

	// CreateEventHappening validation
	_, err := h.facade.CreateEventHappening(ctx, "", providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
		RequestID: "req-1",
		Spec:      calendariusmodels.EventHappeningSpec{Title: "Title"},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	_, err = h.facade.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
		RequestID: "req-1",
		Spec:      calendariusmodels.EventHappeningSpec{Title: ""},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	// GetEventHappening validation
	_, err = h.facade.GetEventHappening(ctx, "", providerPrimarySpace, "hap1")
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	_, err = h.facade.GetEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, "invalid@id")
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	// UpdateEventHappening validation
	_, err = h.facade.UpdateEventHappening(ctx, "", providerPrimarySpace, "hap1", calendariusmodels.UpdateEventHappeningRequest{
		RequestID: "req-1", ExpectedVersion: 1,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	_, err = h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, "invalid@id", calendariusmodels.UpdateEventHappeningRequest{
		RequestID: "req-1", ExpectedVersion: 1,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	_, err = h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, "hap1", calendariusmodels.UpdateEventHappeningRequest{
		RequestID: "req-1", ExpectedVersion: 0,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)

	// ListEventHappenings validation
	_, err = h.facade.ListEventHappenings(ctx, "", providerPrimarySpace)
	assert.ErrorIs(t, err, contract4calendarius.ErrInvalidEventHappening)
}

func TestEventHappenings_Create_CorruptStorageState(t *testing.T) {
	ctx := context.Background()

	t.Run("target_happening_already_exists_without_receipt", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		scope := calendariusmodels.EventHappeningRequestScope{
			PrincipalID: providerPrimaryUser,
			SpaceID:     providerPrimarySpace,
			RequestID:   "req-target-exists",
		}
		targetID := deterministicEventHappeningID(scope)
		h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			ID: targetID, SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Orphan"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		_, err := h.facade.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-target-exists",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "New target"},
		})
		require.Error(t, err)
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)
	})

	t.Run("audit_already_exists_without_receipt", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		scope := calendariusmodels.EventHappeningRequestScope{
			PrincipalID: providerPrimaryUser,
			SpaceID:     providerPrimarySpace,
			RequestID:   "req-audit-exists",
		}
		auditID := eventScopeHash("audit", scope)
		audit := newEventAudit(scope, calendariusmodels.EventHappeningOperationCreate, "hap1", time.Now().UTC())
		record := dalrecord.NewRecordWithData(
			dbo4calendarius.NewEventHappeningAuditKey(coretypes.SpaceID(providerPrimarySpace), auditID),
			audit,
		)
		err := h.db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Insert(ctx, record)
		})
		require.NoError(t, err)

		_, err = h.facade.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-audit-exists",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Audit exists"},
		})
		require.Error(t, err)
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)
	})

	t.Run("corrupt_receipt_stored", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					mockGetRecord: func(record dalrecord.Record) (bool, error) {
						if record.Key().Collection() == const4calendarius.EventHappeningReceiptsCollection {
							receipt := record.Data().(*dbo4calendarius.EventHappeningReceiptDbo)
							receipt.PrincipalID = "wrong-user"
							receipt.SpaceID = providerPrimarySpace
							receipt.RequestID = "req-corrupt-receipt"
							return true, nil
						}
						return false, nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-corrupt-receipt",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Corrupt receipt"},
		})
		require.Error(t, err)
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)
	})

	t.Run("space_module_invalid_brief", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					mockGetRecord: func(record dalrecord.Record) (bool, error) {
						if record.Key().Collection() == dbo4spaceus.SpaceModulesCollection {
							mod := record.Data().(*dbo4calendarius.CalendariusSpaceDbo)
							mod.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
								"bad": {HappeningBase: dbo4calendarius.HappeningBase{Title: ""}},
							}
							return true, nil
						}
						return false, nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-bad-brief",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Valid Title"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid Calendarius Space projection")
	})
}

func TestEventHappenings_Create_HierarchyEdgeCases(t *testing.T) {
	h := newEventEdgeHarness(t)
	ctx := context.Background()

	t.Run("parent_projection_error", func(t *testing.T) {
		parentID := "corrupt-parent-title"
		h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			ID: parentID, SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: ""}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		_, err := h.facade.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID:             "child-to-broken-parent",
			ParentHappeningID:     parentID,
			ExpectedParentVersion: 1,
			Spec:                  calendariusmodels.EventHappeningSpec{Title: "Child Event"},
		})
		require.Error(t, err)
	})
}

func TestEventHappenings_Create_StorageFailures(t *testing.T) {
	ctx := context.Background()

	t.Run("ensure_happening_absent_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failGet: func(key *dalrecord.Key) error {
						if key.Collection() == const4calendarius.HappeningsCollection {
							return errors.New("simulated happening get error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-fail-happening-absent",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Title"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "simulated happening get error")
	})

	t.Run("ensure_audit_absent_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failGet: func(key *dalrecord.Key) error {
						if key.Collection() == const4calendarius.EventHappeningAuditsCollection {
							return errors.New("simulated audit get error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-fail-audit-absent",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Title"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "simulated audit get error")
	})

	t.Run("persist_parent_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		parentID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Parent"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failSet: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.HappeningsCollection {
							return errors.New("simulated parent set error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID:             "child-fail-parent-set",
			ParentHappeningID:     parentID,
			ExpectedParentVersion: 1,
			Spec:                  calendariusmodels.EventHappeningSpec{Title: "Child"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist hierarchy parent")
	})

	t.Run("persist_happening_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failInsert: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.HappeningsCollection {
							return errors.New("simulated happening insert error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-fail-happening-insert",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Title"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist Event Happening")
	})

	t.Run("persist_hierarchy_replay_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		parentID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Parent"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failInsert: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.HierarchyAttachmentReceiptsCollection {
							return errors.New("simulated replay insert error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID:             "child-fail-replay-insert",
			ParentHappeningID:     parentID,
			ExpectedParentVersion: 1,
			Spec:                  calendariusmodels.EventHappeningSpec{Title: "Child"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist hierarchy replay")
	})

	t.Run("persist_audit_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failInsert: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.EventHappeningAuditsCollection {
							return errors.New("simulated audit insert error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-fail-audit-insert",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Title"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist Event audit")
	})

	t.Run("persist_receipt_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failInsert: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.EventHappeningReceiptsCollection {
							return errors.New("simulated receipt insert error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		_, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
			RequestID: "req-fail-receipt-insert",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Title"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist Event receipt")
	})
}

func TestEventHappenings_Update_EdgeCases(t *testing.T) {
	ctx := context.Background()

	t.Run("ensure_audit_absent_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		hapID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Title"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failGet: func(key *dalrecord.Key) error {
						if key.Collection() == const4calendarius.EventHappeningAuditsCollection {
							return errors.New("simulated update audit get error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		newTitle := "Changed Title"
		_, err := f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-fail-audit-absent-upd",
			ExpectedVersion: 1,
			Title:           &newTitle,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "simulated update audit get error")
	})

	t.Run("receipt_lookup_fails", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		hapID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Title"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failGet: func(key *dalrecord.Key) error {
						if key.Collection() == const4calendarius.EventHappeningReceiptsCollection {
							return errors.New("simulated update receipt get error")
						}
						return nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)
		newTitle := "Changed Title"
		_, err := f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-fail-receipt-get",
			ExpectedVersion: 1,
			Title:           &newTitle,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "simulated update receipt get error")
	})

	t.Run("non_event_kind_or_unknown_type", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		slotID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "slot", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Slot happening"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		_, err := h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, slotID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-upd-slot",
			ExpectedVersion: 1,
		})
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)
	})

	t.Run("closed_happening", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		closedID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "canceled", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Canceled"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		_, err := h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, closedID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-upd-closed",
			ExpectedVersion: 1,
		})
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningClosed)
	})

	t.Run("current_projection_error", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		hapID := "hap-broken-current"
		h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			ID: hapID, SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: ""}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		_, err := h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-upd-broken-proj",
			ExpectedVersion: 1,
		})
		require.Error(t, err)
	})

	t.Run("max_safe_integer_version_conflict", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		maxVerID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active",
			Version:   calendariusmodels.EventHappeningMaxSafeInteger,
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Max Version"},
			CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		newTitle := "New Title Changed"
		_, err := h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, maxVerID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-upd-max-ver",
			ExpectedVersion: calendariusmodels.EventHappeningMaxSafeInteger,
			Title:           &newTitle,
		})
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)
	})

	t.Run("max_safe_integer_refuses_an_unchanged_update", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		id := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active",
			Version:   calendariusmodels.EventHappeningMaxSafeInteger,
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Max Version"},
			CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})
		before := h.Observe(t, providerPrimarySpace)
		_, err := h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, id, calendariusmodels.UpdateEventHappeningRequest{
			RequestID: "req-unchanged-max-ver", ExpectedVersion: calendariusmodels.EventHappeningMaxSafeInteger,
		})
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)
		assert.Equal(t, before, h.Observe(t, providerPrimarySpace))
	})

	t.Run("space_module_invalid_brief_on_update", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		hapID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Title"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		mockDB := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					mockGetRecord: func(record dalrecord.Record) (bool, error) {
						if record.Key().Collection() == dbo4spaceus.SpaceModulesCollection {
							mod := record.Data().(*dbo4calendarius.CalendariusSpaceDbo)
							mod.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
								"bad": {HappeningBase: dbo4calendarius.HappeningBase{Title: ""}},
							}
							return true, nil
						}
						return false, nil
					},
				}
			},
		}
		f := NewEventHappeningsFacade(mockDB)

		newTitle := "Changed Title"
		_, err := f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-upd-bad-brief",
			ExpectedVersion: 1,
			Title:           &newTitle,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid Calendarius Space projection")
	})

	t.Run("storage_failures", func(t *testing.T) {
		h := newEventEdgeHarness(t)
		hapID := h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			SpaceID: providerPrimarySpace, Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "Title"}, CreatedBy: providerPrimaryUser, CreatedAt: time.Now().UTC(),
		})

		newTitle := "Changed Title"

		// 1. Set happening fails
		mockDB1 := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failSet: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.HappeningsCollection {
							return errors.New("simulated update happening set error")
						}
						return nil
					},
				}
			},
		}
		f1 := NewEventHappeningsFacade(mockDB1)
		_, err := f1.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-fail-upd-set",
			ExpectedVersion: 1,
			Title:           &newTitle,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist Event Happening update")

		// 2. Insert audit fails
		mockDB2 := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failInsert: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.EventHappeningAuditsCollection {
							return errors.New("simulated update audit insert error")
						}
						return nil
					},
				}
			},
		}
		f2 := NewEventHappeningsFacade(mockDB2)
		_, err = f2.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-fail-upd-audit",
			ExpectedVersion: 1,
			Title:           &newTitle,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist Event audit")

		// 3. Insert receipt fails
		mockDB3 := eventEdgeMockDB{
			DB: h.db,
			txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return eventEdgeMockTx{
					ReadwriteTransaction: tx,
					failInsert: func(record dalrecord.Record) error {
						if record.Key().Collection() == const4calendarius.EventHappeningReceiptsCollection {
							return errors.New("simulated update receipt insert error")
						}
						return nil
					},
				}
			},
		}
		f3 := NewEventHappeningsFacade(mockDB3)
		_, err = f3.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, hapID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID:       "req-fail-upd-receipt",
			ExpectedVersion: 1,
			Title:           &newTitle,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "persist Event receipt")
	})
}
