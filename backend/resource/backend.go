package resource

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	corev2 "github.com/sensu/core/v2"
	"github.com/sensu/sensu-go/backend/messaging"
	"github.com/sensu/sensu-go/backend/store"
	"github.com/sensu/sensu-go/system"
	"github.com/sensu/sensu-go/types"
)

type eventInfo struct {
	status       uint32
	timestampSec int64
}

type BackendResource struct {
	nsStore           store.NamespaceStore
	entityStore       store.EntityStore
	bus               messaging.MessageBus
	backendEntity     *corev2.Entity
	lastEvents        map[string]*eventInfo
	repeatIntervalSec int64
	labels            map[string]string
	annotations       map[string]string
	systemInfo        func(bool) (types.System, error)
}

// Option configures a BackendResource.
type Option func(*BackendResource)

// WithLabels sets the labels applied to the persisted backend entity.
func WithLabels(labels map[string]string) Option {
	return func(br *BackendResource) {
		br.labels = labels
	}
}

// WithAnnotations sets the annotations applied to the persisted backend entity.
func WithAnnotations(annotations map[string]string) Option {
	return func(br *BackendResource) {
		br.annotations = annotations
	}
}

const (
	// ComponentSecrets represents the secrets component of the Sensu backend
	ComponentSecrets = "secrets"

	// The default Sensu system namespace
	systemNamespaceName = "sensu-system"
)

func New(nsStore store.NamespaceStore, entityStore store.EntityStore, bus messaging.MessageBus, opts ...Option) *BackendResource {
	br := &BackendResource{
		nsStore:           nsStore,
		entityStore:       entityStore,
		bus:               bus,
		lastEvents:        map[string]*eventInfo{},
		repeatIntervalSec: int64(30),
		systemInfo:        system.Info,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(br)
		}
	}
	return br
}

func (br *BackendResource) EnsureBackendResources(ctx context.Context) error {
	ns, err := br.nsStore.GetNamespace(ctx, systemNamespaceName)
	if err != nil {
		return err
	}

	if ns == nil {
		err = br.nsStore.CreateNamespace(ctx, &types.Namespace{Name: systemNamespaceName})
		if err != nil {
			return err
		}
	}

	backendEntity, err := br.getEntity()
	if err != nil {
		return err
	}
	err = br.entityStore.UpdateEntity(ctx, backendEntity)
	if err != nil {
		return err
	}

	br.backendEntity = backendEntity

	return nil
}

func (br *BackendResource) GenerateBackendEvent(component string, status uint32, output string) error {
	if br.backendEntity == nil {
		return errors.New("backend entity doesn't exist")
	}

	now := time.Now().Unix()
	if lastEvent, ok := br.lastEvents[component]; ok {
		if lastEvent.status == status && now-lastEvent.timestampSec < br.repeatIntervalSec {
			return nil
		}
	}

	id := uuid.New()
	event := &corev2.Event{
		Timestamp: now,
		Entity:    br.backendEntity,
		Check: &corev2.Check{
			ObjectMeta: corev2.NewObjectMeta(component, systemNamespaceName),
			Issued:     now,
			Executed:   now,
			Output:     output,
			Status:     status,
		},
		ObjectMeta: corev2.NewObjectMeta("", systemNamespaceName),
		ID:         id[:],
	}
	err := br.bus.Publish(messaging.TopicEventRaw, event)
	if err == nil {
		br.lastEvents[component] = &eventInfo{
			status:       status,
			timestampSec: now,
		}
	}

	return err
}

func (br *BackendResource) getEntity() (*corev2.Entity, error) {
	systemInfoFn := br.systemInfo
	if systemInfoFn == nil {
		systemInfoFn = system.Info
	}
	systemInfo, err := systemInfoFn(true)
	if err != nil {
		return nil, err
	}
	meta := corev2.NewObjectMeta(systemInfo.Hostname, systemNamespaceName)
	for k, v := range br.labels {
		meta.Labels[k] = v
	}
	for k, v := range br.annotations {
		meta.Annotations[k] = v
	}
	return &corev2.Entity{
		EntityClass: corev2.EntityBackendClass,
		ObjectMeta:  meta,
		System:      systemInfo,
	}, nil
}
