package facade4calendarius

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/firestore/apiv1/firestorepb"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// firestoreCommitWire keeps the last committed document. Only the transport is
// local: the real Firestore SDK encodes what it receives.
type firestoreCommitWire struct {
	firestorepb.UnimplementedFirestoreServer
	mu     sync.Mutex
	fields map[string]*firestorepb.Value
}

func (w *firestoreCommitWire) Commit(_ context.Context, request *firestorepb.CommitRequest) (*firestorepb.CommitResponse, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fields = request.Writes[0].GetUpdate().GetFields()
	now := timestamppb.Now()
	return &firestorepb.CommitResponse{CommitTime: now, WriteResults: []*firestorepb.WriteResult{{UpdateTime: now}}}, nil
}

// newFirestoreFieldPaths returns a function giving the path of every field the
// Firestore SDK writes for a document, array elements as "[]".
func newFirestoreFieldPaths(t *testing.T) func(data any) []string {
	t.Helper()
	wire := new(firestoreCommitWire)
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	firestorepb.RegisterFirestoreServer(server, wire)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); _ = listener.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	conn, err := grpc.NewClient("passthrough:///receipt-wire",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client, err := firestore.NewClient(ctx, "demo-receipt-wire", option.WithGRPCConn(conn), option.WithoutAuthentication())
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return func(data any) (paths []string) {
		t.Helper()
		_, err := client.Doc("wire/doc").Set(ctx, data)
		require.NoError(t, err)
		wire.mu.Lock()
		defer wire.mu.Unlock()
		var walk func(path string, value *firestorepb.Value)
		walkFields := func(prefix string, fields map[string]*firestorepb.Value) {
			for name, value := range fields {
				paths = append(paths, prefix+name)
				walk(prefix+name, value)
			}
		}
		walk = func(path string, value *firestorepb.Value) {
			walkFields(path+".", value.GetMapValue().GetFields())
			for _, element := range value.GetArrayValue().GetValues() {
				walk(path+"[]", element)
			}
		}
		walkFields("", wire.fields)
		return paths
	}
}

func participantPaths(paths []string) (found []string) {
	for _, path := range paths {
		if strings.Contains(strings.ToLower(path), "participant") {
			found = append(found, path)
		}
	}
	return found
}

// Participants are stored on the canonical Happening only: no receipt (or
// audit) has a field for them in Firestore, not even an empty one.
func TestEventReceiptHasNoParticipantFieldsInFirestore(t *testing.T) {
	ctx := context.Background()
	fieldPaths := newFirestoreFieldPaths(t)
	h := newEventEdgeHarness(t)
	var receipts []*dbo4calendarius.EventHappeningReceiptDbo
	var audits []any
	f := NewEventHappeningsFacade(eventEdgeMockDB{DB: h.db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return eventEdgeMockTx{ReadwriteTransaction: tx, failInsert: func(record dalrecord.Record) error {
			switch record.Key().Collection() {
			case const4calendarius.EventHappeningReceiptsCollection:
				receipts = append(receipts, record.Data().(*dbo4calendarius.EventHappeningReceiptDbo))
			case const4calendarius.EventHappeningAuditsCollection:
				audits = append(audits, record.Data())
			}
			return nil
		}}
	}})
	created, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, calendariusmodels.CreateEventHappeningRequest{
		RequestID: "wire-create", Spec: calendariusmodels.EventHappeningSpec{Title: "Session"}, Participants: []string{"buyer1"},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"buyer1"}, created.Event.ParticipantIDs)
	for i, requestID := range []string{"wire-changed", "wire-unchanged"} {
		_, err = f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, created.Event.ID, calendariusmodels.UpdateEventHappeningRequest{
			RequestID: requestID, ExpectedVersion: created.Event.Version + int64(i), Participants: &[]string{"buyer1", "mentor1"},
		})
		require.NoError(t, err)
	}
	require.Len(t, receipts, 3)
	require.Len(t, audits, 3)

	for _, receipt := range receipts {
		// Any other encoding a DAL may use gets no participants either.
		assert.Nil(t, receipt.OriginalMutation.Event.ParticipantIDs, receipt.RequestID)
		paths := fieldPaths(receipt)
		assert.Contains(t, paths, "originalMutation.Event.Title", "the walker must see the nested mutation")
		assert.Empty(t, participantPaths(paths), receipt.RequestID)

		// The contract's firestore:"-" holds on its own too.
		unstripped := *receipt
		unstripped.OriginalMutation.Event.ParticipantIDs = []string{"buyer1"}
		assert.ElementsMatch(t, paths, fieldPaths(&unstripped), "stating participants must not change the stored shape")
	}
	for _, audit := range audits {
		assert.Empty(t, participantPaths(fieldPaths(audit)))
	}

	// Control: the walker does find them where they are stored.
	stored := dbo4calendarius.NewHappeningEntry(providerPrimarySpace, created.Event.ID)
	require.NoError(t, h.db.Get(ctx, stored.Record))
	assert.Equal(t, []string{"participantIDs"}, participantPaths(fieldPaths(stored.Data)))
}

// A receipt stored with participants by any other means still replays without.
func TestReplayEventMutationNeverStatesParticipants(t *testing.T) {
	receipt := &dbo4calendarius.EventHappeningReceiptDbo{Operation: calendariusmodels.EventHappeningOperationCreate}
	receipt.OriginalMutation.Event.ParticipantIDs = []string{"buyer1"}
	replay, err := replayEventMutation(receipt, calendariusmodels.EventHappeningRequestScope{}, calendariusmodels.EventHappeningOperationCreate, "", "")
	require.NoError(t, err)
	assert.Nil(t, replay.Event.ParticipantIDs)
	assert.Equal(t, calendariusmodels.EventHappeningReused, replay.Disposition)
}
