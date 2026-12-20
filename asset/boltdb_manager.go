package asset

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/prometheus/client_golang/prometheus"
	corev2 "github.com/sensu/core/v2"
	metricspkg "github.com/sensu/sensu-go/metrics"
	"github.com/sirupsen/logrus"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/time/rate"
)

const (
	// FetchDuration is the name of the prometheus summary vec used to track
	// average latencies of asset fetching.
	FetchDuration = "sensu_go_asset_fetch_duration"

	// ExpandDuration is the name of the prometheus summary vec used to track
	// average latencies of asset expansion.
	ExpandDuration = "sensu_go_asset_expand_duration"
)

var (
	assetBucketName = []byte("assets")

	fetchDuration = prometheus.NewSummaryVec(
		prometheus.SummaryOpts{
			Name:       FetchDuration,
			Help:       "asset fetching latency distribution",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		},
		[]string{metricspkg.StatusLabelName, "name", "namespace"},
	)

	expandDuration = prometheus.NewSummaryVec(
		prometheus.SummaryOpts{
			Name:       ExpandDuration,
			Help:       "asset expansion latency distribution",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		},
		[]string{metricspkg.StatusLabelName, "name", "namespace"},
	)
)

func init() {
	if err := prometheus.Register(fetchDuration); err != nil {
		panic(metricspkg.FormatRegistrationErr(FetchDuration, err))
	}
	if err := prometheus.Register(expandDuration); err != nil {
		panic(metricspkg.FormatRegistrationErr(ExpandDuration, err))
	}
}

func GetBoltDBConnection(cacheDir string) (*bolt.DB, error) {
	// create agent cache directory if it doesn't already exist
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return nil, err
	}

	logger.WithField("cache", cacheDir).Debug("initializing cache directory")
	db, err := bolt.Open(filepath.Join(cacheDir, dbName), 0600, &bolt.Options{Timeout: 60 * time.Second})
	if err != nil {
		return nil, err
	}
	logger.WithField("cache", cacheDir).Debug("done initializing cache directory")
	return db, nil
}

// NewBoltDBGetter returns a new default asset Getter. If fetcher, verifier, or
// expander are nil, the getter will use the built-in components.
func NewBoltDBGetter(db *bolt.DB,
	localStorage string,
	trustedCAFile string,
	fetcher Fetcher,
	verifier Verifier,
	expander Expander,
	limiter *rate.Limiter) Getter {

	if fetcher == nil {
		fetcher = &httpFetcher{
			Limiter:       limiter,
			trustedCAFile: trustedCAFile,
		}
	}

	if expander == nil {
		expander = defaultExpander
	}

	if verifier == nil {
		verifier = defaultVerifier
	}

	return &boltDBAssetManager{
		localStorage: localStorage,
		db:           db,
		fetcher:      fetcher,
		expander:     expander,
		verifier:     verifier,
	}
}

// boltDBAssetManager is responsible for the installing and storing the metadata
// for assets backed by an instance of BoltDB on the local filesystem.
// Concurrent installs of the same asset are serialized with a per-asset lock
// (see lockInstall), so that downloading an asset does not require holding a
// BoltDB write transaction -- and thereby blocking every other writer -- for
// the duration of the download.
type boltDBAssetManager struct {
	localStorage string
	db           *bolt.DB
	fetcher      Fetcher
	expander     Expander
	verifier     Verifier

	installMu sync.Mutex
	installs  map[string]*installLock
}

// installLock serializes installs of a single asset. refs counts the
// goroutines holding or waiting on the lock, so the entry can be removed
// from the manager's map once the last one is done.
type installLock struct {
	mu   sync.Mutex
	refs int
}

// lockInstall blocks until no other goroutine is installing the asset with
// the given key, and returns the function that releases the lock.
func (b *boltDBAssetManager) lockInstall(key string) func() {
	b.installMu.Lock()
	if b.installs == nil {
		b.installs = make(map[string]*installLock)
	}
	lock, ok := b.installs[key]
	if !ok {
		lock = &installLock{}
		b.installs[key] = lock
	}
	lock.refs++
	b.installMu.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		b.installMu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(b.installs, key)
		}
		b.installMu.Unlock()
	}
}

// Get returns the installed asset for the given SHA, installing it first if
// necessary.
//
// If a value is returned from BoltDB, we return the deserialized asset stored
// there. If deserialization fails, we assume there is some level of
// corruption and attempt to re-install the asset.
//
// Installation (fetch, verify and expand) happens outside any BoltDB
// transaction, so a slow download does not block unrelated writers. Only the
// final metadata write uses a short write transaction, which re-checks for a
// concurrently installed asset before storing the new one.
func (b *boltDBAssetManager) Get(ctx context.Context, asset *corev2.Asset) (*RuntimeAsset, error) {
	key := []byte(asset.GetSha512())

	localAsset, err := b.getInstalled(key)
	if err != nil {
		return nil, err
	}
	if localAsset != nil {
		return b.touchInstalled(key, localAsset, asset), nil
	}

	// Serialize installs of this asset: concurrent callers wait here instead
	// of downloading and expanding over each other, and then find the asset
	// installed below.
	unlock := b.lockInstall(asset.GetSha512())
	defer unlock()

	localAsset, err = b.getInstalled(key)
	if err != nil {
		return nil, err
	}
	if localAsset != nil {
		return b.touchInstalled(key, localAsset, asset), nil
	}

	localAsset, err = b.install(ctx, asset)
	if err != nil {
		return nil, err
	}

	// Store the installed asset in a short write transaction. Re-check for
	// an existing entry first, in case another manager sharing this
	// database installed the asset while we were downloading it.
	var storedAsset *RuntimeAsset
	if err := b.db.Update(func(tx *bolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists(assetBucketName)
		if err != nil {
			return err
		}

		if value := bucket.Get(key); value != nil {
			var existing *RuntimeAsset
			if err := json.Unmarshal(value, &existing); err == nil {
				existing.LastAccessed = time.Now().Unix()
				if updatedJSON, marshalErr := json.Marshal(existing); marshalErr == nil {
					if err := bucket.Put(key, updatedJSON); err != nil {
						return err
					}
				}
				storedAsset = existing
				return nil
			}
		}

		assetJSON, err := json.Marshal(localAsset)
		if err != nil {
			return err
		}
		if err := bucket.Put(key, assetJSON); err != nil {
			return err
		}
		storedAsset = localAsset
		return nil
	}); err != nil {
		return nil, err
	}

	storedAsset.Name = asset.Name
	storedAsset.SHA512 = asset.Sha512
	return storedAsset, nil
}

// getInstalled returns the asset stored under key, or nil if there is none
// or the stored value cannot be deserialized.
func (b *boltDBAssetManager) getInstalled(key []byte) (*RuntimeAsset, error) {
	var localAsset *RuntimeAsset
	err := b.db.View(func(tx *bolt.Tx) error {
		// If the key exists, the bucket should already exist.
		bucket := tx.Bucket(assetBucketName)
		if bucket == nil {
			return nil
		}

		if value := bucket.Get(key); value != nil {
			// deserialize asset
			if err := json.Unmarshal(value, &localAsset); err == nil {
				return nil
			}
			localAsset = nil
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return localAsset, nil
}

// touchInstalled records a last-accessed update for an installed asset and
// returns it. A failure to persist the timestamp is logged, not fatal.
func (b *boltDBAssetManager) touchInstalled(key []byte, localAsset *RuntimeAsset, asset *corev2.Asset) *RuntimeAsset {
	localAsset.Name = asset.Name
	localAsset.SHA512 = asset.Sha512
	if err := b.updateLastAccessed(key, localAsset); err != nil {
		logger.WithError(err).Debug("failed to update asset last accessed timestamp")
	}
	return localAsset
}

// install fetches, verifies and expands an asset. It must not be called
// while holding a BoltDB transaction.
func (b *boltDBAssetManager) install(ctx context.Context, asset *corev2.Asset) (*RuntimeAsset, error) {
	tmpFile, err := b.fetchWithDuration(ctx, asset)
	if err != nil {
		logger.WithFields(logrus.Fields{
			"asset": asset.Name,
		}).WithError(err).Error("failed to fetch asset")
		return nil, err
	}
	defer tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	if err := b.verifier.Verify(tmpFile, asset.Sha512); err != nil {
		// Attempt to retrieve the size of the downloaded asset
		var size uint64
		if fileInfo, err := tmpFile.Stat(); err == nil {
			size = uint64(fileInfo.Size())
		}

		return nil, fmt.Errorf(
			"could not validate downloaded asset %q (%s): %s",
			asset.Name, humanize.Bytes(size), err,
		)
	}

	assetPath, err := b.expandWithDuration(tmpFile, asset)
	if err != nil {
		return nil, err
	}

	return &RuntimeAsset{
		Path:         assetPath,
		LastAccessed: time.Now().Unix(),
	}, nil
}

func (b *boltDBAssetManager) fetchWithDuration(ctx context.Context, asset *corev2.Asset) (file *os.File, err error) {
	timer := prometheus.NewTimer(prometheus.ObserverFunc(func(v float64) {
		status := metricspkg.StatusLabelSuccess
		if err != nil {
			status = metricspkg.StatusLabelError
		}
		fetchDuration.
			WithLabelValues(status, asset.ObjectMeta.Name, asset.ObjectMeta.Namespace).
			Observe(v * float64(1000))
	}))
	defer timer.ObserveDuration()

	return b.fetcher.Fetch(ctx, asset.URL, asset.Headers)
}

func (b *boltDBAssetManager) expandWithDuration(tmpFile *os.File, asset *corev2.Asset) (assetPath string, err error) {
	timer := prometheus.NewTimer(prometheus.ObserverFunc(func(v float64) {
		status := metricspkg.StatusLabelSuccess
		if err != nil {
			status = metricspkg.StatusLabelError
		}
		expandDuration.
			WithLabelValues(status, asset.ObjectMeta.Name, asset.ObjectMeta.Namespace).
			Observe(v * float64(1000))
	}))
	defer timer.ObserveDuration()

	assetPath = filepath.Join(b.localStorage, asset.Sha512)
	return assetPath, b.expander.Expand(tmpFile, assetPath)
}

// updateLastAccessed updates the LastAccessed timestamp for an asset in the database
func (b *boltDBAssetManager) updateLastAccessed(key []byte, runtimeAsset *RuntimeAsset) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket(assetBucketName)
		if bucket == nil {
			return fmt.Errorf("asset bucket not found")
		}

		// Update the timestamp
		runtimeAsset.LastAccessed = time.Now().Unix()

		// Serialize and store the updated asset
		assetJSON, err := json.Marshal(runtimeAsset)
		if err != nil {
			return fmt.Errorf("failed to marshal asset: %w", err)
		}

		return bucket.Put(key, assetJSON)
	})
}

// FindUnusedAssets scans the database for assets older than lastAccessedTimestamp
func FindUnusedAssets(db *bolt.DB, lastAccessedTimestamp int64) ([]RuntimeAsset, error) {
	var unusedAssets []RuntimeAsset

	err := db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket(assetBucketName)
		if bucket == nil {
			logger.Error("no assets bucket found in database")
			return nil
		}

		return bucket.ForEach(func(key, value []byte) error {
			var runtimeAsset RuntimeAsset

			// Unmarshal the asset data
			if err := json.Unmarshal(value, &runtimeAsset); err != nil {
				// Log and skip corrupted entries
				logger.WithError(err).WithField("sha512", string(key)).Warn("skipping corrupted asset entry")
				return nil
			}

			// Check if asset is expired
			if runtimeAsset.LastAccessed != 0 && runtimeAsset.LastAccessed < lastAccessedTimestamp {
				unusedAssets = append(unusedAssets, runtimeAsset)
			}

			return nil
		})
	})

	return unusedAssets, err
}

// DeleteAsset deletes from database and cache
func DeleteAsset(db *bolt.DB, runtimeAsset RuntimeAsset) error {
	key := []byte(runtimeAsset.SHA512)

	err := db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket(assetBucketName)
		if bucket == nil {
			// Nothing to delete
			return nil
		}

		value := bucket.Get(key)
		if value == nil {
			// No matching asset
			return nil
		}

		// Delete the record
		if err := bucket.Delete(key); err != nil {
			return fmt.Errorf("failed to delete asset with sha512 %s: %w", runtimeAsset.SHA512, err)
		}

		return nil
	})

	if err != nil {
		return fmt.Errorf("failed to remove asset from database: %w", err)
	}

	// Remove from filesystem
	if runtimeAsset.Path != "" {
		if err := os.RemoveAll(runtimeAsset.Path); err != nil {
			// Log the filesystem error but don't fail the operation
			// since the database entry is already removed
			logger.WithError(err).WithField("path", runtimeAsset.Path).Warn("failed to remove asset from filesystem during cleanup")
		}
	}

	return nil
}
