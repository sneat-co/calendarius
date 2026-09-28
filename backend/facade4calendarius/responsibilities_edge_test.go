package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type respEdgeMockTx struct {
	dal.ReadwriteTransaction
	failGet    func(key *dalrecord.Key) error
	failInsert func(record dalrecord.Record) error
}

func (tx respEdgeMockTx) Get(ctx context.Context, record dalrecord.Record) error {
	if tx.failGet != nil {
		if err := tx.failGet(record.Key()); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Get(ctx, record)
}

func (tx respEdgeMockTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	if tx.failInsert != nil {
		if err := tx.failInsert(record); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Insert(ctx, record, opts...)
}

type respEdgeMockROTx struct {
	dal.ReadTransaction
	failGet func(key *dalrecord.Key) error
}

func (tx respEdgeMockROTx) Get(ctx context.Context, record dalrecord.Record) error {
	if tx.failGet != nil {
		if err := tx.failGet(record.Key()); err != nil {
			return err
		}
	}
	return tx.ReadTransaction.Get(ctx, record)
}

type respEdgeMockDB struct {
	dal.DB
	txWrapper   func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
	roTxWrapper func(tx dal.ReadTransaction) dal.ReadTransaction
}

func (m respEdgeMockDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrapped := tx
		if m.txWrapper != nil {
			wrapped = m.txWrapper(tx)
		}
		return f(ctx, wrapped)
	}, options...)
}

func (m respEdgeMockDB) RunReadonlyTransaction(ctx context.Context, f dal.ROTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		wrapped := tx
		if m.roTxWrapper != nil {
			wrapped = m.roTxWrapper(tx)
		}
		return f(ctx, wrapped)
	}, options...)
}

func TestScheduledResponsibilitiesFacade_New_NilDB(t *testing.T) {
	assert.Panics(t, func() {
		NewScheduledResponsibilitiesFacade(nil)
	})
}

func TestScheduledResponsibilities_Helpers(t *testing.T) {
	// mapResponsibilityError
	unauth := mapResponsibilityError(facade.ErrUnauthenticated)
	assert.ErrorIs(t, unauth, contract4calendarius.ErrResponsibilityUnauthorized)

	unauth2 := mapResponsibilityError(facade.ErrUnauthorized)
	assert.ErrorIs(t, unauth2, contract4calendarius.ErrResponsibilityUnauthorized)

	customErr := errors.New("custom error")
	assert.Equal(t, customErr, mapResponsibilityError(customErr))

	// assignedContact with Fixed assignment
	fixedSpec := calendariusmodels.ScheduledResponsibilitySpec{
		FirstDate: "2026-09-07",
		Assignment: calendariusmodels.ResponsibilityAssignmentPolicy{
			Mode:             calendariusmodels.ResponsibilityAssignmentFixed,
			RosterContactIDs: []string{"contact-fixed"},
		},
	}
	assert.Equal(t, "contact-fixed", assignedContact(fixedSpec, "2026-09-07"))

	// assignedContact before first date
	rotatingSpec := responsibilitySpec()
	assert.Equal(t, "", assignedContact(rotatingSpec, "2026-08-01"))
}

func TestScheduledResponsibilities_Create_ValidationAndErrors(t *testing.T) {
	ctx, db, f := newResponsibilityFacade(t)

	// 1. Invalid request (e.g. empty spec title)
	_, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-invalid",
		Spec:      calendariusmodels.ScheduledResponsibilitySpec{},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	// 2. Invalid happeningFields.ext JSON
	_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-invalid-ext",
		Spec:      responsibilitySpec(),
		HappeningFields: &calendariusmodels.ResponsibilityHappeningFields{
			Ext: map[string]json.RawMessage{"test": json.RawMessage(`{invalid json`)},
		},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)
	assert.Contains(t, err.Error(), "happeningFields.ext")

	// 3. Invalid happeningFields.related JSON
	_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-invalid-related",
		Spec:      responsibilitySpec(),
		HappeningFields: &calendariusmodels.ResponsibilityHappeningFields{
			Related: json.RawMessage(`{invalid json`),
		},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)
	assert.Contains(t, err.Error(), "happeningFields.related")

	// 3b. Invalid happeningFields.related refs
	_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-invalid-related-refs",
		Spec:      responsibilitySpec(),
		HappeningFields: &calendariusmodels.ResponsibilityHappeningFields{
			Related: json.RawMessage(`{"contactus":{"contacts":{"":{}}}}`),
		},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	// 4. Roster contact not in household
	badRosterSpec := responsibilitySpec()
	badRosterSpec.Assignment.RosterContactIDs = []string{"nonexistent-contact"}
	_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-bad-roster",
		Spec:      badRosterSpec,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)
	assert.Contains(t, err.Error(), "is not an active household member")

	// 5. Existing receipt conflict: operation mismatch
	conflictReceiptID := responsibilityReceiptID("alice", "req-conflict-op")
	rRecord := dalrecord.NewRecordWithData(
		dbo4calendarius.NewResponsibilityReceiptKey(responsibilityTestSpace, conflictReceiptID),
		&dbo4calendarius.ResponsibilityReceiptDbo{
			Operation:   "other_op",
			Fingerprint: "fp123",
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rRecord)
	}))
	_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-conflict-op",
		Spec:      responsibilitySpec(),
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityRequestConflict)

	// 6. Existing receipt but happening not found on replay
	replayMissingHapReceiptID := responsibilityReceiptID("alice", "req-replay-missing")
	reqValid := calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-replay-missing",
		Spec:      responsibilitySpec(),
	}
	fp := responsibilityFingerprint("create", reqValid)
	rRecord2 := dalrecord.NewRecordWithData(
		dbo4calendarius.NewResponsibilityReceiptKey(responsibilityTestSpace, replayMissingHapReceiptID),
		&dbo4calendarius.ResponsibilityReceiptDbo{
			Operation:   "create",
			Fingerprint: fp,
			HappeningID: "nonexistent-happening",
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rRecord2)
	}))
	_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), reqValid)
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityNotFound)

	// 7. Receipt tx.Get returns unexpected DB error
	mockDBReceiptErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.Collection() == const4calendarius.ResponsibilityReceiptCollection {
						return errors.New("simulated receipt get error")
					}
					return nil
				},
			}
		},
	}
	fReceiptErr := NewScheduledResponsibilitiesFacade(mockDBReceiptErr)
	_, err = fReceiptErr.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-db-err-receipt",
		Spec:      responsibilitySpec(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated receipt get error")

	// 8. loadActiveMemberContacts fails
	mockDBContactsErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.ID == const4contactus.ExtensionID {
						return errors.New("simulated contactus get error")
					}
					return nil
				},
			}
		},
	}
	fContactsErr := NewScheduledResponsibilitiesFacade(mockDBContactsErr)
	_, err = fContactsErr.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-db-err-contacts",
		Spec:      responsibilitySpec(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "load active household contacts")

	// 9. tx.Insert on Happening fails
	mockDBHapInsertErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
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
	fHapInsertErr := NewScheduledResponsibilitiesFacade(mockDBHapInsertErr)
	_, err = fHapInsertErr.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-db-err-hap-insert",
		Spec:      responsibilitySpec(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated happening insert error")

	// 10. Successful replay on Create
	first, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-replay-success",
		Spec:      responsibilitySpec(),
	})
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.ResponsibilityCreated, first.Disposition)

	second, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "req-replay-success",
		Spec:      responsibilitySpec(),
	})
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.ResponsibilityReused, second.Disposition)
	assert.Equal(t, first.Responsibility.ID, second.Responsibility.ID)
}

func TestScheduledResponsibilities_List_ValidationAndErrors(t *testing.T) {
	ctx, db, f := newResponsibilityFacade(t)

	// Create a valid responsibility first
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "create-for-list",
		Spec:      responsibilitySpec(),
	})
	require.NoError(t, err)

	now := time.Now().UTC()

	// 1. Invalid time window (from >= to)
	_, err = f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID, now, now)
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	// 2. Window exceeding 366 days
	_, err = f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID, now, now.Add(367*24*time.Hour))
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	// 3. Happening not found
	_, err = f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), "nonexistent-hap", now, now.Add(24*time.Hour))
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityNotFound)

	// 4. loadActiveMemberContacts fails in List
	mockDBContactsErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.ID == const4contactus.ExtensionID {
						return errors.New("simulated contacts get error in list")
					}
					return nil
				},
			}
		},
	}
	fContactsErr := NewScheduledResponsibilitiesFacade(mockDBContactsErr)
	_, err = fContactsErr.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID, now, now.Add(24*time.Hour))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "load active household contacts")


	// 6. loadCompletion fails with generic DB error
	mockDBCompletionErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.Collection() == const4calendarius.ResponsibilityCompletionCollection {
						return errors.New("simulated completion get error")
					}
					return nil
				},
			}
		},
	}
	fCompletionErr := NewScheduledResponsibilitiesFacade(mockDBCompletionErr)
	_, err = fCompletionErr.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated completion get error")
}

func TestScheduledResponsibilities_Complete_ValidationAndErrors(t *testing.T) {
	ctx, db, f := newResponsibilityFacade(t)

	// Create valid responsibility and get an occurrence
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "create-for-complete",
		Spec:      responsibilitySpec(),
	})
	require.NoError(t, err)

	occurrences, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	validRef := occurrences[0].Ref

	// 1. Invalid request (e.g. empty request ID)
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "",
		Ref:       validRef,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	// 2. Receipt conflict (different operation or fingerprint)
	conflictReceiptID := responsibilityReceiptID("alice", "req-complete-conflict")
	rRecord := dalrecord.NewRecordWithData(
		dbo4calendarius.NewResponsibilityReceiptKey(responsibilityTestSpace, conflictReceiptID),
		&dbo4calendarius.ResponsibilityReceiptDbo{
			Operation:   "other_op",
			Fingerprint: "fp123",
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rRecord)
	}))
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-conflict",
		Ref:       validRef,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityRequestConflict)

	// 3. Receipt replay with nil Completion
	reqNilComp := calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-nil-comp",
		Ref:       validRef,
	}
	fpNilComp := responsibilityFingerprint("complete", reqNilComp)
	rRecordNilComp := dalrecord.NewRecordWithData(
		dbo4calendarius.NewResponsibilityReceiptKey(responsibilityTestSpace, responsibilityReceiptID("alice", "req-nil-comp")),
		&dbo4calendarius.ResponsibilityReceiptDbo{
			Operation:   "complete",
			Fingerprint: fpNilComp,
			Completion:  nil,
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rRecordNilComp)
	}))
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), reqNilComp)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corrupt responsibility completion receipt")

	// 4. Receipt tx.Get returns unexpected DB error
	mockDBReceiptErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.Collection() == const4calendarius.ResponsibilityReceiptCollection {
						return errors.New("simulated receipt get error in complete")
					}
					return nil
				},
			}
		},
	}
	fReceiptErr := NewScheduledResponsibilitiesFacade(mockDBReceiptErr)
	_, err = fReceiptErr.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-db-err-receipt",
		Ref:       validRef,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated receipt get error in complete")

	// 5. loadResponsibility fails (happening not found)
	missingRef := validRef
	missingRef.HappeningID = "nonexistent-hap"
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-missing-hap",
		Ref:       missingRef,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityNotFound)

	// 6. canonicalOccurrenceRef fails: date before first date, invalid date format, or wrong weekday
	badDateRef := validRef
	badDateRef.Date = "2020-01-01"
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-past-date",
		Ref:       badDateRef,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	invalidFormatRef := validRef
	invalidFormatRef.Date = "invalid-date"
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-invalid-date-format",
		Ref:       invalidFormatRef,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)

	wrongDayRef := validRef
	wrongDayRef.Date = "2026-09-08" // Tuesday, but responsibility is on Monday
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-wrong-day",
		Ref:       wrongDayRef,
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)


	// 7. loadActiveMemberContacts fails in Complete
	mockDBContactsErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.ID == const4contactus.ExtensionID {
						return errors.New("simulated contacts get error in complete")
					}
					return nil
				},
			}
		},
	}
	fContactsErr := NewScheduledResponsibilitiesFacade(mockDBContactsErr)
	_, err = fContactsErr.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-contacts-err",
		Ref:       validRef,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "load active household contacts")

	// 8. loadCompletion fails in Complete
	mockDBCompErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.Collection() == const4calendarius.ResponsibilityCompletionCollection {
						return errors.New("simulated completion get error in complete")
					}
					return nil
				},
			}
		},
	}
	fCompErr := NewScheduledResponsibilitiesFacade(mockDBCompErr)
	_, err = fCompErr.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-load-comp-err",
		Ref:       validRef,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated completion get error in complete")

	// 9. tx.Insert on completion fails
	mockDBCompInsertErr := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failInsert: func(record dalrecord.Record) error {
					if record.Key().Collection() == const4calendarius.ResponsibilityCompletionCollection {
						return errors.New("simulated completion insert error")
					}
					return nil
				},
			}
		},
	}
	fCompInsertErr := NewScheduledResponsibilitiesFacade(mockDBCompInsertErr)
	_, err = fCompInsertErr.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		RequestID: "req-complete-insert-comp-err",
		Ref:       validRef,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated completion insert error")
}

func TestScheduledResponsibilities_LoadResponsibility_EdgeCases(t *testing.T) {
	ctx, db, _ := newResponsibilityFacade(t)

	// 1. Generic DB error
	mockDB := respEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return respEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					return errors.New("simulated get error")
				},
			}
		},
	}
	err := mockDB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := loadResponsibility(ctx, tx, responsibilityTestSpace, "any-id")
		assert.EqualError(t, err, "simulated get error")
		return nil
	})
	require.NoError(t, err)

	// 2. Responsibility is nil or wrong kind or not active
	nonTaskHapID := "hap-non-task"
	dboNonTask := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindBooking, // Not Task
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Non Task",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				responsibilitySlotID: {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start:             dbo4calendarius.DateTime{Date: "2026-09-07", Time: "18:00"},
							End:               dbo4calendarius.DateTime{Time: "19:00"},
							DurationInMinutes: 60,
							TimeZone:          "UTC",
						},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{"mo"},
					},
				},
			},
			Responsibility: nil,
		},
	}
	dboNonTask.UserIDs = []string{"alice"}
	dboNonTask.RelatedIDs = []string{"-"}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(responsibilityTestSpace, nonTaskHapID), dboNonTask))
	}))
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := loadResponsibility(ctx, tx, responsibilityTestSpace, nonTaskHapID)
		assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityNotFound)
		return nil
	})
	require.NoError(t, err)
}
