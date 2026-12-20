package asset

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/sensu/sensu-go/types"
)

type mockFetcher struct {
	pass bool
}

func (m *mockFetcher) Fetch(context.Context, string, map[string]string) (*os.File, error) {
	if m.pass {
		return os.CreateTemp(os.TempDir(), "boltdb_manager_test_fetcher")
	}

	return nil, errors.New("")
}

type mockVerifier struct {
	pass bool
}

func (m *mockVerifier) Verify(f io.ReadSeeker, sha512 string) error {
	if m.pass {
		return nil
	}
	return errors.New("")
}

type mockExpander struct {
	pass bool
}

func (m *mockExpander) Expand(f io.ReadSeeker, path string) error {
	if m.pass {
		return nil
	}

	return errors.New("")
}

func TestGetExistingAsset(t *testing.T) {
	t.Parallel()

	tmpFile, err := os.CreateTemp(os.TempDir(), "asset_test_get_existing_asset.db")
	if err != nil {
		t.Fatalf("unable to create test boltdb file: %v", err)
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	db, err := bolt.Open(tmpFile.Name(), 0666, &bolt.Options{})
	if err != nil {
		t.Fatalf("unable to open boltdb in test: %v", err)
	}
	defer db.Close()

	path := "path"
	sha := "sha"

	a := &types.Asset{
		Sha512: sha,
	}
	runtimeAsset := &RuntimeAsset{
		Path:         path,
		LastAccessed: 0, // Not relevant for this test
	}

	runtimeAssetJSON, err := json.Marshal(runtimeAsset)
	if err != nil {
		t.Fatalf("unable to marshal runtime asset in test: %v", err)
	}

	if err := db.Update(func(tx *bolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists([]byte("assets"))
		if err != nil {
			return err
		}
		return bucket.Put([]byte(a.Sha512), runtimeAssetJSON)
	}); err != nil {
		t.Fatalf("unable to update boltdb: %v", err)
	}

	manager := &boltDBAssetManager{
		db: db,
	}

	fetchedAsset, err := manager.Get(context.TODO(), a)
	if err != nil {
		t.Logf("expected no error getting asset, got: %v", err)
		t.Failed()
	}

	if fetchedAsset.Path != path {
		t.Logf("expected asset path %s, got %s", runtimeAsset.Path, path)
		t.Failed()
	}
}

func TestGetNonexistentAsset(t *testing.T) {
	t.Parallel()

	tmpFile, err := os.CreateTemp(os.TempDir(), "asset_test_get_nonexistent_asset.db")
	if err != nil {
		t.Fatalf("unable to create test boltdb file: %v", err)
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	db, err := bolt.Open(tmpFile.Name(), 0666, &bolt.Options{})
	if err != nil {
		t.Fatalf("unable to open boltdb in test: %v", err)
	}
	defer db.Close()

	manager := &boltDBAssetManager{
		db:      db,
		fetcher: &mockFetcher{false},
	}

	a := &types.Asset{
		URL: "nonexistent.tar",
	}

	runtimeAsset, err := manager.Get(context.TODO(), a)
	if runtimeAsset != nil {
		t.Logf("expected nil runtime asset, got %v", runtimeAsset)
		t.Failed()
	}

	if err == nil {
		t.Log("expected error, got nil")
		t.Failed()
	}
}

func TestGetInvalidAsset(t *testing.T) {
	t.Parallel()

	tmpFile, err := os.CreateTemp(os.TempDir(), "asset_test_get_invalid_asset.db")
	if err != nil {
		t.Fatalf("unable to create test boltdb file: %v", err)
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	db, err := bolt.Open(tmpFile.Name(), 0666, &bolt.Options{})
	if err != nil {
		t.Fatalf("unable to open boltdb in test: %v", err)
	}
	defer db.Close()

	manager := &boltDBAssetManager{
		db:       db,
		fetcher:  &mockFetcher{true},
		verifier: &mockVerifier{false},
	}

	a := &types.Asset{
		URL: "",
	}

	runtimeAsset, err := manager.Get(context.TODO(), a)
	if runtimeAsset != nil {
		t.Logf("expected nil runtime asset, got %v", runtimeAsset)
		t.Failed()
	}

	if err == nil {
		t.Log("expected error, got nil")
		t.Failed()
	}
}

func TestFailedExpand(t *testing.T) {
	t.Parallel()

	tmpFile, err := os.CreateTemp(os.TempDir(), "asset_test_get_invalid_asset.db")
	if err != nil {
		t.Fatalf("unable to create test boltdb file: %v", err)
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	db, err := bolt.Open(tmpFile.Name(), 0666, &bolt.Options{})
	if err != nil {
		t.Fatalf("unable to open boltdb in test: %v", err)
	}
	defer db.Close()

	manager := &boltDBAssetManager{
		db:       db,
		fetcher:  &mockFetcher{true},
		verifier: &mockVerifier{true},
		expander: &mockExpander{false},
	}

	a := &types.Asset{
		URL: "",
	}

	runtimeAsset, err := manager.Get(context.TODO(), a)
	if runtimeAsset != nil {
		t.Logf("expected nil runtime asset, got %v", runtimeAsset)
		t.Fail()
	}

	if err == nil {
		t.Log("expected error, got nil")
		t.Fail()
	}
}

func TestSuccessfulGetAsset(t *testing.T) {
	t.Parallel()

	tmpFile, err := os.CreateTemp(os.TempDir(), "asset_test_get_invalid_asset.db")
	if err != nil {
		t.Fatalf("unable to create test boltdb file: %v", err)
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	db, err := bolt.Open(tmpFile.Name(), 0666, &bolt.Options{})
	if err != nil {
		t.Fatalf("unable to open boltdb in test: %v", err)
	}
	defer db.Close()

	manager := &boltDBAssetManager{
		db:       db,
		fetcher:  &mockFetcher{true},
		verifier: &mockVerifier{true},
		expander: &mockExpander{true},
	}

	a := &types.Asset{
		ObjectMeta: types.ObjectMeta{
			Name:      "asset",
			Namespace: "default",
		},
		Sha512: "sha",
		URL:    "path",
	}

	runtimeAsset, err := manager.Get(context.TODO(), a)
	if err != nil {
		t.Logf("expected no error, got: %v", err)
		t.Fail()
	}

	if runtimeAsset == nil {
		t.Log("expected runtime asset, got nil")
		// can't continue, will panic on runtimeAsset.LibDir()
		t.FailNow()
	}

	d := runtimeAsset.LibDir()

	if d == "" {
		t.Logf("expected lib directory, got: %s", d)
		t.Fail()
	}

	runtimeAsset, err = manager.Get(context.TODO(), a)
	if err != nil {
		t.Logf("expected not to receive error, got: %v", err)
		t.Fail()
	}

	if runtimeAsset == nil {
		t.Log("expected runtime asset, got nil")
		// can't continue, will panic on runtimeAsset.LibDir()
		t.FailNow()
	}

	if d2 := runtimeAsset.LibDir(); d2 != d {
		t.Logf("expected lib path to be %s, got %s", d, d2)
		t.Fail()
	}
}

type blockingFetcher struct {
	started chan struct{}
	release chan struct{}
}

func (m *blockingFetcher) Fetch(context.Context, string, map[string]string) (*os.File, error) {
	close(m.started)
	<-m.release
	return os.CreateTemp(os.TempDir(), "boltdb_manager_test_blocking_fetcher")
}

// TestGetDoesNotHoldWriteTransactionDuringFetch ensures a slow download does
// not block unrelated BoltDB writers (e.g. last-accessed updates for other
// assets) for its whole duration.
func TestGetDoesNotHoldWriteTransactionDuringFetch(t *testing.T) {
	tmpFile, err := os.CreateTemp(os.TempDir(), "asset_test_get_blocking_fetch.db")
	if err != nil {
		t.Fatalf("unable to create test boltdb file: %v", err)
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	db, err := bolt.Open(tmpFile.Name(), 0666, &bolt.Options{})
	if err != nil {
		t.Fatalf("unable to open boltdb in test: %v", err)
	}
	defer db.Close()

	fetcher := &blockingFetcher{started: make(chan struct{}), release: make(chan struct{})}
	manager := &boltDBAssetManager{
		localStorage: t.TempDir(),
		db:           db,
		fetcher:      fetcher,
		verifier:     &mockVerifier{true},
		expander:     &mockExpander{true},
	}
	a := &types.Asset{
		ObjectMeta: types.ObjectMeta{Name: "asset", Namespace: "default"},
		Sha512:     "sha-blocking",
		URL:        "path",
	}

	type result struct {
		asset *RuntimeAsset
		err   error
	}
	done := make(chan result, 1)
	go func() {
		asset, err := manager.Get(context.Background(), a)
		done <- result{asset, err}
	}()

	<-fetcher.started

	writeDone := make(chan error, 1)
	go func() {
		writeDone <- db.Update(func(tx *bolt.Tx) error {
			bucket, err := tx.CreateBucketIfNotExists([]byte("assets"))
			if err != nil {
				return err
			}
			return bucket.Put([]byte("other"), []byte("{}"))
		})
	}()

	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("unrelated write failed during fetch: %v", err)
		}
	case <-time.After(5 * time.Second):
		close(fetcher.release)
		<-done
		t.Fatal("unrelated BoltDB write blocked while asset fetch was in progress")
	}

	close(fetcher.release)
	res := <-done
	if res.err != nil {
		t.Fatalf("expected no error getting asset, got: %v", res.err)
	}
	if res.asset == nil {
		t.Fatal("expected runtime asset, got nil")
	}
}
