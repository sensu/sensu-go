package resource

import (
	"context"
	"errors"
	"testing"
	"time"

	corev2 "github.com/sensu/core/v2"
	"github.com/sensu/sensu-go/backend/messaging"
	"github.com/sensu/sensu-go/backend/store"
	"github.com/sensu/sensu-go/system"
	"github.com/sensu/sensu-go/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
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
	br.systemInfo = func(bool) (types.System, error) {
		return system.MockInfo(), nil
	}
	var err error
	br.backendEntity, err = br.getEntity()
	require.NoError(t, err)
	br.repeatIntervalSec = 2

	mmb.On("Publish", messaging.TopicEventRaw, mock.MatchedBy(func(input interface{}) bool {
		return input.(*corev2.Event).Check.Output != "6"
	})).Return(nil)
	mmb.On("Publish", messaging.TopicEventRaw, mock.MatchedBy(func(input interface{}) bool {
		return input.(*corev2.Event).Check.Output == "6"
	})).Return(errors.New("oops"))

	// First event - ok status
	err = br.GenerateBackendEvent("secrets", 0, "1")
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

func TestBackendResource_EnsureBackendResources_LabelsAndAnnotations(t *testing.T) {
	ctx := context.Background()
	mes := &mockEntityStore{}
	mns := &mockNamespaceStore{}
	mmb := &mockMessageBus{published: []*corev2.Event{}}

	labels := map[string]string{
		"cluster": "docker-compose",
		"env":     "prod",
	}
	annotations := map[string]string{
		"owner": "platform",
	}

	br := New(mns, mes, mmb, WithLabels(labels), WithAnnotations(annotations))
	br.systemInfo = func(bool) (types.System, error) {
		return system.MockInfo(), nil
	}

	var storedEntity *types.Entity
	mns.On("GetNamespace", ctx, systemNamespaceName).Return(&types.Namespace{Name: systemNamespaceName}, nil)
	mes.On("UpdateEntity", ctx, mock.AnythingOfType("*v2.Entity")).Run(func(args mock.Arguments) {
		storedEntity = args.Get(1).(*types.Entity)
	}).Return(nil)
	mmb.On("Publish", messaging.TopicEventRaw, mock.AnythingOfType("*v2.Event")).Return(nil)

	require.NoError(t, br.EnsureBackendResources(ctx))
	require.NotNil(t, storedEntity)
	assert.Equal(t, corev2.EntityBackendClass, storedEntity.EntityClass)
	assert.Equal(t, systemNamespaceName, storedEntity.Namespace)
	assert.Equal(t, system.MockInfo().Hostname, storedEntity.Name)
	assert.Equal(t, labels, storedEntity.Labels)
	assert.Equal(t, annotations, storedEntity.Annotations)

	// Mutating the original maps must not mutate the persisted backend entity.
	labels["cluster"] = "mutated"
	annotations["owner"] = "mutated"
	assert.Equal(t, "docker-compose", storedEntity.Labels["cluster"])
	assert.Equal(t, "platform", storedEntity.Annotations["owner"])

	// Generated backend events should include the entity labels and annotations.
	require.NoError(t, br.GenerateBackendEvent(ComponentSecrets, 0, "ok"))
	require.Len(t, mmb.published, 1)
	assert.Equal(t, "docker-compose", mmb.published[0].Entity.Labels["cluster"])
	assert.Equal(t, "platform", mmb.published[0].Entity.Annotations["owner"])
}

func TestBackendResource_EnsureBackendResources_DefaultEmptyMaps(t *testing.T) {
	ctx := context.Background()
	mes := &mockEntityStore{}
	mns := &mockNamespaceStore{}
	mmb := &mockMessageBus{}

	br := New(mns, mes, mmb)
	br.systemInfo = func(bool) (types.System, error) {
		return system.MockInfo(), nil
	}

	var storedEntity *types.Entity
	mns.On("GetNamespace", ctx, systemNamespaceName).Return((*types.Namespace)(nil), nil)
	mns.On("CreateNamespace", ctx, &types.Namespace{Name: systemNamespaceName}).Return(nil)
	mes.On("UpdateEntity", ctx, mock.AnythingOfType("*v2.Entity")).Run(func(args mock.Arguments) {
		storedEntity = args.Get(1).(*types.Entity)
	}).Return(nil)

	require.NoError(t, br.EnsureBackendResources(ctx))
	require.NotNil(t, storedEntity)
	assert.NotNil(t, storedEntity.Labels)
	assert.Empty(t, storedEntity.Labels)
	assert.NotNil(t, storedEntity.Annotations)
	assert.Empty(t, storedEntity.Annotations)
}

func TestBackendResource_New_NilAndOverrideOptions(t *testing.T) {
	ctx := context.Background()
	mes := &mockEntityStore{}
	mns := &mockNamespaceStore{}
	mmb := &mockMessageBus{}

	br := New(
		mns,
		mes,
		mmb,
		nil,
		WithLabels(map[string]string{"cluster": "old"}),
		WithLabels(map[string]string{"cluster": "new"}),
		WithAnnotations(nil),
	)
	br.systemInfo = func(bool) (types.System, error) {
		return system.MockInfo(), nil
	}

	var storedEntity *types.Entity
	mns.On("GetNamespace", ctx, systemNamespaceName).Return(&types.Namespace{Name: systemNamespaceName}, nil)
	mes.On("UpdateEntity", ctx, mock.AnythingOfType("*v2.Entity")).Run(func(args mock.Arguments) {
		storedEntity = args.Get(1).(*types.Entity)
	}).Return(nil)

	require.NoError(t, br.EnsureBackendResources(ctx))
	require.NotNil(t, storedEntity)
	assert.Equal(t, map[string]string{"cluster": "new"}, storedEntity.Labels)
	assert.NotNil(t, storedEntity.Annotations)
	assert.Empty(t, storedEntity.Annotations)
}

func TestBackendResource_EnsureBackendResources_Errors(t *testing.T) {
	t.Run("GetNamespace error", func(t *testing.T) {
		ctx := context.Background()
		mes := &mockEntityStore{}
		mns := &mockNamespaceStore{}
		mmb := &mockMessageBus{}

		br := New(mns, mes, mmb, WithLabels(map[string]string{"a": "b"}))
		mns.On("GetNamespace", ctx, systemNamespaceName).Return((*types.Namespace)(nil), errors.New("ns lookup failed"))

		err := br.EnsureBackendResources(ctx)
		require.Error(t, err)
		assert.Nil(t, br.backendEntity)
		mes.AssertNotCalled(t, "UpdateEntity", mock.Anything, mock.Anything)
	})

	t.Run("CreateNamespace error", func(t *testing.T) {
		ctx := context.Background()
		mes := &mockEntityStore{}
		mns := &mockNamespaceStore{}
		mmb := &mockMessageBus{}

		br := New(mns, mes, mmb)
		mns.On("GetNamespace", ctx, systemNamespaceName).Return((*types.Namespace)(nil), nil)
		mns.On("CreateNamespace", ctx, &types.Namespace{Name: systemNamespaceName}).Return(errors.New("create ns failed"))

		err := br.EnsureBackendResources(ctx)
		require.Error(t, err)
		assert.Nil(t, br.backendEntity)
		mes.AssertNotCalled(t, "UpdateEntity", mock.Anything, mock.Anything)
	})

	t.Run("systemInfo error", func(t *testing.T) {
		ctx := context.Background()
		mes := &mockEntityStore{}
		mns := &mockNamespaceStore{}
		mmb := &mockMessageBus{}

		br := New(mns, mes, mmb)
		br.systemInfo = func(bool) (types.System, error) {
			return types.System{}, errors.New("system info failed")
		}
		mns.On("GetNamespace", ctx, systemNamespaceName).Return(&types.Namespace{Name: systemNamespaceName}, nil)

		err := br.EnsureBackendResources(ctx)
		require.Error(t, err)
		assert.Nil(t, br.backendEntity)
		mes.AssertNotCalled(t, "UpdateEntity", mock.Anything, mock.Anything)
	})

	t.Run("UpdateEntity error", func(t *testing.T) {
		ctx := context.Background()
		mes := &mockEntityStore{}
		mns := &mockNamespaceStore{}
		mmb := &mockMessageBus{}

		br := New(mns, mes, mmb, WithLabels(map[string]string{"env": "prod"}))
		br.systemInfo = func(bool) (types.System, error) {
			return system.MockInfo(), nil
		}
		mns.On("GetNamespace", ctx, systemNamespaceName).Return(&types.Namespace{Name: systemNamespaceName}, nil)
		mes.On("UpdateEntity", ctx, mock.AnythingOfType("*v2.Entity")).Return(errors.New("etcd write failed"))

		err := br.EnsureBackendResources(ctx)
		require.Error(t, err)
		assert.Nil(t, br.backendEntity)
	})
}

func TestBackendResource_GenerateBackendEvent_NoEntity(t *testing.T) {
	br := New(&mockNamespaceStore{}, &mockEntityStore{}, &mockMessageBus{})
	err := br.GenerateBackendEvent(ComponentSecrets, 0, "ok")
	require.EqualError(t, err, "backend entity doesn't exist")
}
