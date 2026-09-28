package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/stretchr/testify/assert"
)

type mockGetMultiTx struct {
	dal.ReadwriteTransaction
	fn func(ctx context.Context, records []dalrecord.Record) error
}

func (m mockGetMultiTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if m.fn != nil {
		return m.fn(ctx, records)
	}
	return nil
}

func TestGetHappeningContactRecords(t *testing.T) {
	ctx := context.Background()

	newParams := func() *dal4calendarius.HappeningWorkerParams {
		return &dal4calendarius.HappeningWorkerParams{
			CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
				SpaceModuleEntry: dal4calendarius.NewCalendariusSpaceEntry("space1"),
			},
			Happening: dbo4calendarius.NewHappeningEntry("space1", "h1"),
		}
	}

	req := &dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: "space1"},
			HappeningID:  "h1",
		},
		Contacts: []dto4calendarius.HappeningContactRef{
			{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{
					ID: "c1",
				},
			},
			{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{
					SpaceID: "otherspace",
					ID:      "c2",
				},
			},
		},
	}

	t.Run("get_multi_fails", func(t *testing.T) {
		params := newParams()
		tx := mockGetMultiTx{
			fn: func(_ context.Context, _ []dalrecord.Record) error {
				return errors.New("get_multi failed")
			},
		}
		_, err := getHappeningContactRecords(ctx, tx, req, params)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get records")
	})

	t.Run("space_module_record_error", func(t *testing.T) {
		params := newParams()
		tx := mockGetMultiTx{
			fn: func(_ context.Context, records []dalrecord.Record) error {
				records[1].SetError(errors.New("db disk failure"))
				return nil
			},
		}
		_, err := getHappeningContactRecords(ctx, tx, req, params)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get contactus team record")
	})

	t.Run("happening_not_found", func(t *testing.T) {
		params := newParams()
		tx := mockGetMultiTx{
			fn: func(_ context.Context, records []dalrecord.Record) error {
				// Neither happening nor module entry exists
				records[0].SetError(dalrecord.ErrRecordNotFound)
				records[1].SetError(dalrecord.ErrRecordNotFound)
				return nil
			},
		}
		_, err := getHappeningContactRecords(ctx, tx, req, params)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "happening not found")
	})

	t.Run("contact_not_found", func(t *testing.T) {
		params := newParams()
		tx := mockGetMultiTx{
			fn: func(_ context.Context, records []dalrecord.Record) error {
				// Happening exists
				records[0].SetError(dalrecord.ErrNoError)
				// contact records[2] does not exist
				records[2].SetError(dalrecord.ErrRecordNotFound)
				return nil
			},
		}
		_, err := getHappeningContactRecords(ctx, tx, req, params)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "contact not found")
	})

	t.Run("all_records_exist_success", func(t *testing.T) {
		params := newParams()
		tx := mockGetMultiTx{
			fn: func(_ context.Context, records []dalrecord.Record) error {
				for _, r := range records {
					r.SetError(dalrecord.ErrNoError)
				}
				return nil
			},
		}
		contacts, err := getHappeningContactRecords(ctx, tx, req, params)
		assert.NoError(t, err)
		assert.Len(t, contacts, 2)
	})
}
