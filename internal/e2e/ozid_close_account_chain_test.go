package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	bffconfig "github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/ent/accountdeletion"
	"github.com/kongken/mono/internal/bff/ent/schema"
	filesrvfiles "github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/metro/ent/riderline"
	"github.com/kongken/mono/internal/platform/blobstore"
	"github.com/kongken/mono/internal/tripmap/ent/cityvisit"
	"github.com/kongken/mono/internal/tripmap/ent/mediaobject"
	bffmetrov1 "github.com/kongken/mono/pkg/proto/bff/metro/v1"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// flakyBlobs wraps an object store so that deleting can be made to fail, as an S3 outage would.
type flakyBlobs struct {
	filesrvfiles.Store
	failDelete atomic.Bool
}

// The signers are the wrapped store's own: the file service type-asserts them.
func (f *flakyBlobs) SignUpload(ctx context.Context, key string, size int64, mime string, ttl time.Duration) (string, map[string]string, error) {
	return f.Store.(blobstore.UploadSigner).SignUpload(ctx, key, size, mime, ttl)
}

func (f *flakyBlobs) SignDownload(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return f.Store.(blobstore.DownloadSigner).SignDownload(ctx, key, ttl)
}

func (f *flakyBlobs) Delete(ctx context.Context, key string) error {
	if f.failDelete.Load() {
		return errors.New("object store unavailable")
	}
	return f.Store.Delete(ctx, key)
}

// closeAccountStack is the product chain the OzID "close account" page works on: tripmap
// with media in the file service's object store and metro, the metro cleanup failing while `failMetro` is set
// and the object store's deletes failing while `store.failDelete` is set.
type closeAccountStack struct {
	*ChainHarness
	store     *flakyBlobs
	failMetro *atomic.Bool
	uploads   map[string]Upload
}

// newCloseAccountStack runs on an in-memory object store.
func newCloseAccountStack(t *testing.T, extras ...any) *closeAccountStack {
	t.Helper()
	return newCloseAccountStackOn(t, blobstore.NewMemory(), extras...)
}

func newCloseAccountStackOn(t *testing.T, store filesrvfiles.Store, extras ...any) *closeAccountStack {
	t.Helper()
	failMetro := &atomic.Bool{}
	inject := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		if info.FullMethod == "/metro.v1.AccountCleanupService/CleanupUserData" && failMetro.Load() {
			return nil, status.Error(codes.Unavailable, "injected")
		}
		return next(ctx, req)
	}
	flaky := &flakyBlobs{Store: store}
	h := NewChainHarness(t, append([]any{ChainMetro{}, ChainMetroUnary{inject}, filesrvfiles.Store(flaky)}, extras...)...)
	ctx := context.Background()
	sh := h.MetroDB.City.Create().SetSlug("shanghai").SetName("上海").SaveX(ctx)
	h.MetroDB.Line.Create().SetCode("sh-1").SetCityID(sh.ID).SetName("1号线").SetColor("#E4002B").SaveX(ctx)
	return &closeAccountStack{ChainHarness: h, store: flaky, failMetro: failMetro, uploads: map[string]Upload{}}
}

// account registers a user with a tripmap visit, a completed photo (a Tripmap row, a filesrv file and its
// objects, made through the whole chain) and a metro ride. The third value is the photo's file reference,
// the handle of hasObject and hasAllObjects.
func (s *closeAccountStack) account(subject string) (*Browser, string, string) {
	s.T.Helper()
	ctx := context.Background()
	b := s.FreshBrowser()
	id, err := b.Register(ctx, subject, "", subject)
	if err != nil {
		s.T.Fatal(err)
	}
	s.TripmapDB.CityVisit.Create().SetUserID(id).SetRegionCode("330100").SetRegionName("杭州市").SetProvinceCode("330000").SetColor("#4b937d").ExecX(ctx)
	up := s.UploadPhoto(b, "330100", "", true)
	s.uploads[up.FileRef] = up
	if _, err = b.MetroRider.MarkLine(ctx, riderWrite(b, &bffmetrov1.MarkLineRequest{LineCode: "sh-1"})); err != nil {
		s.T.Fatal(err)
	}
	return b, id, up.FileRef
}

// settle runs filesrv's cleanup queue once, as its maintenance tick would: deleting an account removes
// its files at once and leaves the objects to the queue.
func (s *closeAccountStack) settle() {
	s.T.Helper()
	_ = s.Filesrv.Files().Drain(context.Background())
}

// hasObject reports whether any object of the photo (the original or its thumbnail) is in the store;
// hasAllObjects whether all of them are.
func (s *closeAccountStack) hasObject(ref string) bool {
	s.T.Helper()
	return s.AnyPresent(s.uploads[ref].Live)
}

func (s *closeAccountStack) hasAllObjects(ref string) bool {
	s.T.Helper()
	return s.AllPresent(s.uploads[ref].Live)
}

// A restart with a changed configuration never skips a product of a deletion that began: the
// products are fixed when it starts, a missing cleaner holds it (the account stays closed, the
// last product's data stays) and a later correct configuration finishes it, media included.
func TestChainCloseAccountRestartAndConfigChangeNeverSkipAProduct(t *testing.T) {
	s := newCloseAccountStack(t)
	ctx := context.Background()
	a, aID, aKey := s.account("close_a")
	_, _, bKey := s.account("close_b")

	s.failMetro.Store(true)
	req := &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "close-a-1"}
	if err := a.DeleteAccount(ctx, req, aID); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("a failing product must fail the deletion: %v", err)
	}
	// Tripmap, first in the list, is cleaned with its media; metro is not.
	s.settle()
	if s.hasObject(aKey) {
		t.Fatal("the media of the first product survived its cleanup")
	}
	if wf := s.workflowOf(ctx, aID); wf.Stage != schema.DeletionStageCleanup || !slices.Equal(wf.Products, []string{"tripmap", "metro", "filesrv"}) || !slices.Equal(wf.Completed, []string{"tripmap", "filesrv"}) {
		t.Fatalf("workflow after the failing product: %+v", wf)
	}
	aToken := a.RecoveryCookie()

	// The process restarts with metro gone from the configuration (not deployed any more).
	s.dueNow(ctx)
	reduced := s.RestartBFF(func(c *bffconfig.Config) {
		c.Auth.AccountCleanup = []string{"tripmap", "filesrv"}
		delete(c.Upstreams, "metro")
		delete(c.GRPC.Services, "metro")
	})
	if _, err := reduced.RunDeletionsOnce(ctx); err != nil {
		t.Fatal(err)
	}
	wf := s.workflowOf(ctx, aID)
	if wf.Stage != schema.DeletionStageCleanup || !slices.Equal(wf.Completed, []string{"tripmap", "filesrv"}) || wf.LastError == "" {
		t.Fatalf("a missing cleaner must hold the deletion, not skip the product: %+v", wf)
	}
	if n := s.MetroDB.RiderLine.Query().CountX(ctx); n != 2 {
		t.Fatalf("metro data changed while the product was not configured: %d rows", n)
	}
	// Still closed, still readable by the Cookie that started it, and the Cookie is still there.
	if _, err := a.Me(ctx); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("a held deletion reopened the account: %v", err)
	}
	if d, err := a.GetAccountDeletion(ctx); err != nil || d.GetState() != bffv1.AccountDeletionState_ACCOUNT_DELETION_STATE_PENDING || len(d.GetProducts()) != 3 || len(d.GetCompletedProducts()) != 2 {
		t.Fatalf("pending deletion read: %v %v", d, err)
	}
	if a.RecoveryCookie() != aToken || aToken == "" {
		t.Fatal("the recovery Cookie changed while the deletion was held")
	}

	// A restart with the full configuration and a healthy product finishes it, from the persisted state alone.
	s.failMetro.Store(false)
	s.dueNow(ctx)
	full := s.RestartBFF(nil)
	if n, err := full.RunDeletionsOnce(ctx); err != nil || n != 1 {
		t.Fatalf("restart runner: %d %v", n, err)
	}
	if wf = s.workflowOf(ctx, aID); wf.Stage != schema.DeletionStageDone || !slices.Equal(wf.Completed, []string{"tripmap", "filesrv", "metro"}) {
		t.Fatalf("workflow after the restart: %+v", wf)
	}
	if d, err := a.GetAccountDeletion(ctx); err != nil || d.GetState() != bffv1.AccountDeletionState_ACCOUNT_DELETION_STATE_COMPLETED {
		t.Fatalf("receipt after the restart: %v %v", d, err)
	}
	// All of A is gone, nothing of B moved.
	if n := s.MetroDB.RiderLine.Query().CountX(ctx); n != 1 {
		t.Fatalf("%d metro rows left, want only B's", n)
	}
	if n := s.TripmapDB.CityVisit.Query().CountX(ctx); n != 1 {
		t.Fatalf("%d tripmap visits left, want only B's", n)
	}
	s.settle()
	if n := s.TripmapDB.MediaObject.Query().CountX(ctx); n != 1 || !s.hasAllObjects(bKey) || s.hasObject(aKey) {
		t.Fatalf("media: %d rows, B's objects %v, A's objects %v", n, s.hasAllObjects(bKey), s.hasObject(aKey))
	}
}

// While a deletion is unfinished the recovery Cookie is its only credential: nothing the browser or a
// page can call clears it except the finished deletion; the workflow ID opens nothing. The session
// Cookie is a different credential and signing out clears it as usual.
func TestChainCloseAccountKeepsTheRecoveryCookieWhilePending(t *testing.T) {
	s := newCloseAccountStack(t)
	ctx := context.Background()
	a, aID, aKey := s.account("keep_a")

	s.failMetro.Store(true)
	req := &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "keep-a-1"}
	if err := a.DeleteAccount(ctx, req, aID); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("deletion: %v", err)
	}
	token := a.RecoveryCookie()
	if token == "" {
		t.Fatal("no recovery Cookie after the deletion began")
	}
	if a.SessionCookie() == "" {
		t.Fatal("no deletion RPC rewrites the session Cookie: the revoked one stays and is dead on the server")
	}
	if err := a.Logout(ctx); err != nil {
		t.Fatalf("logout of a closed account must be harmless: %v", err)
	}
	if _, err := a.Me(ctx); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("me: %v", err)
	}
	if a.RecoveryCookie() != token {
		t.Fatal("signing out or reading the account cleared the recovery Cookie of an unfinished deletion")
	}
	// It still shows and continues the deletion.
	if d, err := a.GetAccountDeletion(ctx); err != nil || d.GetState() != bffv1.AccountDeletionState_ACCOUNT_DELETION_STATE_PENDING {
		t.Fatalf("read: %v %v", d, err)
	}
	if _, err := a.RetryAccountDeletion(ctx); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("retry while metro is down: %v", err)
	}
	if a.RecoveryCookie() != token {
		t.Fatal("a failed retry cleared the recovery Cookie")
	}
	// The workflow ID is not a credential, as session or recovery Cookie alike.
	wfID := s.BFFDB.AccountDeletion.Query().Where(accountdeletion.UserID(aID)).OnlyX(ctx).ID
	stranger := s.FreshBrowser()
	stranger.SetRecoveryCookie(wfID) // no generation of any credential: it carries a name of its own
	if _, err := stranger.GetAccountDeletion(ctx); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("the workflow ID opened a deletion: %v", err)
	}
	s.failMetro.Store(false)
	d, err := a.RetryAccountDeletion(ctx)
	if err != nil || d.GetState() != bffv1.AccountDeletionState_ACCOUNT_DELETION_STATE_COMPLETED {
		t.Fatalf("final retry: %v %v", d, err)
	}
	if a.RecoveryCookie() != "" {
		t.Fatal("the finished deletion did not clear the recovery Cookie")
	}
	s.settle()
	if s.hasObject(aKey) {
		t.Fatal("media survived the deletion")
	}
}

// A platform administrator cannot close the account on the web: the account stays open and
// nothing is persisted that a later role change could turn into a deletion.
func TestChainCloseAccountRefusesAPlatformAdministrator(t *testing.T) {
	s := newCloseAccountStack(t)
	ctx := context.Background()
	admin := s.FreshBrowser()
	if err := admin.LoginWithRoles(ctx, "close_admin", "ozid-admin"); err != nil {
		t.Fatal(err)
	}
	err := admin.DeleteAccount(ctx, &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "admin-1"})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("a platform administrator closed the account on the web: %v", err)
	}
	if n := s.BFFDB.AccountDeletion.Query().CountX(ctx); n != 0 {
		t.Fatalf("a refused deletion left %d workflow rows", n)
	}
	if _, err = admin.Me(ctx); err != nil {
		t.Fatalf("the account was closed by the refusal: %v", err)
	}
}

// closeAccountSeed is what the browser scenario seeded for one isolated test account.
type closeAccountSeed struct {
	ID  string
	Key string // the photo's file reference
}

// control is the browser scenario's window into the stack behind the front: it reports what is
// left of an isolated test account in the product databases, the object store and the BFF's
// workflow table, and switches the injected metro outage. It only ever touches the accounts
// seeded for the scenario, in the harness's own throwaway schemas and in-memory object store.
func (s *closeAccountStack) control(seeds map[string]closeAccountSeed) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/fail-metro", func(w http.ResponseWriter, r *http.Request) {
		s.failMetro.Store(r.URL.Query().Get("on") == "1")
		w.WriteHeader(http.StatusNoContent)
	})
	// The background runner's pass, for a scenario that must show a deletion finishing while the
	// browser is not looking. With restart=1 the pass is a freshly started BFF's: no memory of the
	// one that began the deletion, only the persisted state.
	mux.HandleFunc("/run-deletions", func(w http.ResponseWriter, r *http.Request) {
		s.dueNow(r.Context())
		runner := s.BFF
		if r.URL.Query().Get("restart") == "1" {
			runner = s.RestartBFF(nil)
		}
		n, err := runner.RunDeletionsOnce(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]int{"ran": n})
	})
	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		seed, ok := seeds[r.URL.Query().Get("subject")]
		if !ok {
			http.Error(w, "unknown test account", http.StatusNotFound)
			return
		}
		ctx := r.Context()
		s.settle() // the harness's stand-in for filesrv's maintenance tick
		stage := "none"
		if wf, err := s.BFFDB.AccountDeletion.Query().Where(accountdeletion.UserID(seed.ID)).Only(ctx); err == nil {
			stage = wf.Stage
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"mediaRows": s.TripmapDB.MediaObject.Query().Where(mediaobject.UserID(seed.ID)).CountX(ctx),
			"object":    s.hasObject(seed.Key),
			"visits":    s.TripmapDB.CityVisit.Query().Where(cityvisit.UserID(seed.ID)).CountX(ctx),
			"metroRows": s.MetroDB.RiderLine.Query().Where(riderline.UserID(seed.ID)).CountX(ctx),
			"workflow":  stage,
		})
	})
	return mux
}

// An object store outage cannot hold an account deletion or lose an object: through the real S3 of
// FILESRV_TEST_S3_* when it is configured (CI's Backend job, where E2E_REQUIRE_REAL_S3=1 makes a
// missing configuration a failure) and an in-memory store otherwise, the deletion completes at once
// (filesrv's rows go in one transaction), the objects stay in filesrv's durable cleanup queue while the
// store refuses the deletes, and once the store is back the queue removes every object of the account
// and leaves another user's alone. The deleted account has no file left that anything could read.
func TestChainCloseAccountRecoversFromAnObjectStoreOutage(t *testing.T) {
	store := objectStoreForChain(t)
	s := newCloseAccountStackOn(t, store)
	ctx := context.Background()
	a, aID, aKey := s.account("s3out_a")
	_, _, bKey := s.account("s3out_b")
	// Every object this test made goes away with it, whatever the outcome (deleting a missing one is fine).
	t.Cleanup(func() {
		for _, up := range s.uploads {
			for _, k := range up.All {
				_ = store.Delete(context.Background(), k)
			}
		}
	})
	if !s.hasAllObjects(aKey) || !s.hasAllObjects(bKey) {
		t.Fatal("objects are missing before the deletion")
	}

	s.store.failDelete.Store(true)
	if err := a.DeleteAccount(ctx, &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "s3out-1"}); err != nil {
		t.Fatalf("an object store outage must not hold the deletion: %v", err)
	}
	if wf := s.workflowOf(ctx, aID); wf.Stage != schema.DeletionStageDone {
		t.Fatalf("workflow during the outage: %+v", wf)
	}
	if _, err := a.Me(ctx); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("the account stayed open: %v", err)
	}
	if n := s.FilesDB.File.Query().CountX(ctx); n != 1 || s.TripmapDB.MediaObject.Query().CountX(ctx) != 1 {
		t.Fatalf("%d files, %d media rows: only the other user's may be left", n, s.TripmapDB.MediaObject.Query().CountX(ctx))
	}
	// The queue holds the objects, and a pass during the outage fails without losing any of them.
	queued := s.FilesDB.FileCleanupObject.Query().CountX(ctx)
	if queued == 0 {
		t.Fatal("nothing is queued for the account's objects")
	}
	if err := s.Filesrv.Files().Drain(ctx); err == nil {
		t.Fatal("a drain against a failing store reported success")
	}
	if !s.hasAllObjects(aKey) || s.FilesDB.FileCleanupObject.Query().CountX(ctx) != queued {
		t.Fatal("the outage lost an object or its queue row")
	}

	s.store.failDelete.Store(false)
	s.dueFiles(ctx)
	if err := s.Filesrv.Files().Drain(ctx); err != nil {
		t.Fatalf("drain after the outage: %v", err)
	}
	if s.hasObject(aKey) {
		t.Fatal("an object of the deleted account is still in the store")
	}
	if !s.hasAllObjects(bKey) {
		t.Fatal("an object of another account was deleted")
	}
	if n := s.FilesDB.FileCleanupObject.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d queue rows left after the drain", n)
	}
	if d, err := a.GetAccountDeletion(ctx); err != nil || d.GetState() != bffv1.AccountDeletionState_ACCOUNT_DELETION_STATE_COMPLETED {
		t.Fatalf("receipt: %v %v", d, err)
	}
}

// dueFiles makes every queued object due now, as if the backoff of a failed delete had passed.
func (h *ChainHarness) dueFiles(ctx context.Context) {
	h.T.Helper()
	if _, err := h.FilesDB.FileCleanupObject.Update().SetDeleteAfter(time.Now().UTC().Add(-time.Second)).Save(ctx); err != nil {
		h.T.Fatal(err)
	}
}
