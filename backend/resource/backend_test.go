package resource

import (
	"context"
	"errors"
	"testing"
	"time"

	corev2 "github.com/sensu/core/v2"
	"github.com/sensu/sensu-go/backend/messaging"
	"github.com/sensu/sensu-go/backend/store"
	"github.com/sensu/sensu-go/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type mockEntityStore struct {
	mock.Mock
}

func (m *mockEntityStore) DeleteEntity(_ context.Context, _ *types.Entity) error {
	panic("should not be called")
}

func (m *mockEntityStore) DeleteEntityByName(_ context.Context, _ string) error {
	panic("should not be called")
}

func (m *mockEntityStore) GetEntities(_ context.Context, _ *store.SelectionPredicate) ([]*types.Entity, error) {
	panic("should not be called")
}

func (m *mockEntityStore) GetEntityByName(_ context.Context, _ string) (*types.Entity, error) {
	panic("should not be called")
}

func (m *mockEntityStore) UpdateEntity(ctx context.Context, entity *types.Entity) error {
	args := m.Called(ctx, entity)
	return args.Error(0)
}

type mockNamespaceStore struct {
	mock.Mock
}

func (m *mockNamespaceStore) CreateNamespace(ctx context.Context, namespace *types.Namespace) error {
	args := m.Called(ctx, namespace)
	return args.Error(0)
}

func (m *mockNamespaceStore) DeleteNamespace(_ context.Context, _ string) error {
	panic("should not be called")
}

func (m *mockNamespaceStore) ListNamespaces(_ context.Context, _ *store.SelectionPredicate) ([]*types.Namespace, error) {
	panic("should not be called")
}

func (m *mockNamespaceStore) GetNamespace(ctx context.Context, name string) (*types.Namespace, error) {
	args := m.Called(ctx, name)
	return args.Get(0).(*types.Namespace), args.Error(1)
}

func (m *mockNamespaceStore) UpdateNamespace(_ context.Context, _ *types.Namespace) error {
	panic("should not be called")
}

type mockMessageBus struct {
	mock.Mock
	published []*corev2.Event
}

func (m *mockMessageBus) Start() error {
	panic("should not be called")
}

func (m *mockMessageBus) Stop() error {
	panic("should not be called")
}

func (m *mockMessageBus) Err() <-chan error {
	panic("should not be called")
}

func (m *mockMessageBus) Name() string {
	panic("should not be called")
}

func (m *mockMessageBus) Subscribe(_ string, _ string, _ messaging.Subscriber) (messaging.Subscription, error) {
	panic("should not be called")
}

func (m *mockMessageBus) Publish(topic string, message interface{}) error {
	args := m.Called(topic, message)
	err := args.Error(0)
	if err == nil {
		m.published = append(m.published, message.(*corev2.Event))
	}
	return err
}

func TestBackendResource_GenerateBackendEvent(t *testing.T) {
	mes := &mockEntityStore{}
	mns := &mockNamespaceStore{}
	mmb := &mockMessageBus{published: []*corev2.Event{}}

	br := New(mns, mes, mmb)
	br.backendEntity, _ = br.getEntity()
	br.repeatIntervalSec = 2

	mmb.On("Publish", messaging.TopicEventRaw, mock.MatchedBy(func(input interface{}) bool {
		return input.(*corev2.Event).Check.Output != "6"
	})).Return(nil)
	mmb.On("Publish", messaging.TopicEventRaw, mock.MatchedBy(func(input interface{}) bool {
		return input.(*corev2.Event).Check.Output == "6"
	})).Return(errors.New("oops"))

	// First event - ok status
	err := br.GenerateBackendEvent("secrets", 0, "1")
	assert.NoError(t, err)

	// Repeated immediately - should not publish because of repeat interval
	err = br.GenerateBackendEvent("secrets", 0, "2")
	assert.NoError(t, err)
	time.Sleep(time.Second * 3)

	// Repeated after a pause - should publish
	err = br.GenerateBackendEvent("secrets", 0, "3")
	assert.NoError(t, err)

	// Critical status - should publish immediately
	err = br.GenerateBackendEvent("secrets", 2, "4")
	assert.NoError(t, err)

	// Repeat critical - should not publish
	err = br.GenerateBackendEvent("secrets", 2, "5")
	assert.NoError(t, err)
	time.Sleep(time.Second * 3)

	// Bus error
	err = br.GenerateBackendEvent("secrets", 2, "6")
	assert.Error(t, err)

	assert.Equal(t, 3, len(mmb.published))
	assert.Equal(t, "1", mmb.published[0].Check.Output)
	assert.Equal(t, "3", mmb.published[1].Check.Output)
	assert.Equal(t, "4", mmb.published[2].Check.Output)
}

func TestBackendResource_EnsureBackendResources_CloudProvider(t *testing.T) {
	ctx := context.Background()
	mes := &mockEntityStore{}
	mns := &mockNamespaceStore{}
	mmb := &mockMessageBus{published: []*corev2.Event{}}

	br := New(mns, mes, mmb, WithCloudProvider("EC2"))

	var storedEntity *types.Entity
	mns.On("GetNamespace", ctx, systemNamespaceName).Return(&types.Namespace{Name: systemNamespaceName}, nil)
	mes.On("UpdateEntity", ctx, mock.AnythingOfType("*v2.Entity")).Run(func(args mock.Arguments) {
		storedEntity = args.Get(1).(*types.Entity)
	}).Return(nil)
	mmb.On("Publish", messaging.TopicEventRaw, mock.AnythingOfType("*v2.Event")).Return(nil)

	assert.NoError(t, br.EnsureBackendResources(ctx))
	if assert.NotNil(t, storedEntity) {
		assert.Equal(t, "EC2", storedEntity.System.CloudProvider)
	}

	assert.NoError(t, br.GenerateBackendEvent(ComponentSecrets, 0, "ok"))
	if assert.Len(t, mmb.published, 1) {
		assert.Equal(t, "EC2", mmb.published[0].Entity.System.CloudProvider)
	}
}
