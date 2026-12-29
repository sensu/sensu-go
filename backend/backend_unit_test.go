package backend

import (
	"context"
	"errors"
	"testing"
	"time"

	corev2 "github.com/sensu/core/v2"
	"github.com/sensu/sensu-go/asset"
	"go.uber.org/atomic"
)

var closedCt atomic.Int64

type mockStopper struct {
	hang   bool
	err    error
	closed int64
}

func (s *mockStopper) Stop() error {
	if s.hang {
		select {}
	}
	s.closed = closedCt.Inc()
	return s.err
}

func (s mockStopper) Name() string {
	return "hi"
}

func TestStopGroupNormalStop(t *testing.T) {
	var sg stopGroup
	stoppers := []*mockStopper{{}, {}, {}, {}}
	for _, s := range stoppers {
		sg.Add(s)
	}
	if err := sg.Stop(); err != nil {
		t.Fatal(err)
	}
	// validate stopper close order
	for i := 1; i < len(stoppers); i++ {
		if stoppers[i].closed != stoppers[i-1].closed-1 {
			t.Errorf("expected stopper %d to be closed before %d", i, i-1)
		}
	}
	// validate erorr handling
	sg.Add(&mockStopper{err: errors.New("err")})
	if err := sg.Stop(); err == nil {
		t.Fatal("expected non-nil error")
	}
}

type stubAssetGetter struct {
	got *corev2.Asset
}

func (s *stubAssetGetter) Get(_ context.Context, a *corev2.Asset) (*asset.RuntimeAsset, error) {
	s.got = a
	return &asset.RuntimeAsset{Name: a.Name}, nil
}

func TestGetBackendEntity_DetectCloudProvider(t *testing.T) {
	origGetCloudProvider := getCloudProvider
	origTimeout := defaultCloudProviderDetectionTimeout
	t.Cleanup(func() {
		getCloudProvider = origGetCloudProvider
		defaultCloudProviderDetectionTimeout = origTimeout
	})

	t.Run("disabled does not invoke detector", func(t *testing.T) {
		called := false
		getCloudProvider = func(context.Context) string {
			called = true
			return "EC2"
		}

		cfg := &Config{DetectCloudProvider: false}
		b := &Backend{Cfg: cfg}
		entity := b.getBackendEntity(context.Background(), cfg)

		if called {
			t.Fatal("expected cloud provider detector not to be called when disabled")
		}
		if entity.System.CloudProvider != "" {
			t.Fatalf("CloudProvider = %q, want empty", entity.System.CloudProvider)
		}
	})

	t.Run("enabled populates CloudProvider with bounded deadline and matches asset filters", func(t *testing.T) {
		var hasDeadline bool
		getCloudProvider = func(ctx context.Context) string {
			_, hasDeadline = ctx.Deadline()
			return "EC2"
		}

		cfg := &Config{DetectCloudProvider: true}
		b := &Backend{Cfg: cfg}
		entity := b.getBackendEntity(context.Background(), cfg)

		if !hasDeadline {
			t.Fatal("expected cloud provider detection context to have a deadline")
		}
		if entity.System.CloudProvider != "EC2" {
			t.Fatalf("CloudProvider = %q, want %q", entity.System.CloudProvider, "EC2")
		}

		stub := &stubAssetGetter{}
		fm := asset.NewFilteredManager(stub, entity)
		multiBuildAsset := &corev2.Asset{
			ObjectMeta: corev2.NewObjectMeta("dummy_mutator", "default"),
			Builds: []*corev2.AssetBuild{
				{
					URL:     "https://on-prem.example/asset.tar.gz",
					Sha512:  "deadbeef",
					Filters: []string{"entity.system.cloud_provider == ''"},
				},
				{
					URL:     "https://s3.amazonaws.com/example/asset.tar.gz",
					Sha512:  "deadbeef",
					Filters: []string{"entity.system.cloud_provider == 'EC2'"},
				},
				{
					URL:     "https://storage.googleapis.com/example/asset.tar.gz",
					Sha512:  "deadbeef",
					Filters: []string{"entity.system.cloud_provider == 'GCP'"},
				},
			},
		}

		if _, err := fm.Get(context.Background(), multiBuildAsset); err != nil {
			t.Fatalf("FilteredManager.Get() unexpected error: %v", err)
		}
		if stub.got == nil {
			t.Fatal("expected matching EC2 asset build to be selected")
		}
		if stub.got.URL != "https://s3.amazonaws.com/example/asset.tar.gz" {
			t.Fatalf("selected build URL = %q, want EC2 build URL", stub.got.URL)
		}
	})

	t.Run("enabled respects timeout when detector blocks", func(t *testing.T) {
		defaultCloudProviderDetectionTimeout = 25 * time.Millisecond
		getCloudProvider = func(ctx context.Context) string {
			<-ctx.Done()
			return ""
		}

		start := time.Now()
		cfg := &Config{DetectCloudProvider: true}
		b := &Backend{Cfg: cfg}
		entity := b.getBackendEntity(context.Background(), cfg)

		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("getBackendEntity blocked for %v, expected bounded timeout", elapsed)
		}
		if entity.System.CloudProvider != "" {
			t.Fatalf("CloudProvider = %q, want empty on timeout", entity.System.CloudProvider)
		}
	})
}
