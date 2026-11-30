package graphql

import (
	"context"
	"testing"

	gql "github.com/graphql-go/graphql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoRejectsCompositeValuesForBuiltInScalarVariables(t *testing.T) {
	service := newScalarVariableTestService(t)
	executorCalled := false
	service.Executor = func(gql.ExecuteParams) *gql.Result {
		executorCalled = true
		return nil
	}

	var nested interface{} = "leaf"
	for i := 0; i < 256; i++ {
		nested = map[string]interface{}{"nested": nested}
	}

	tests := []struct {
		name  string
		field string
	}{
		{name: "string", field: "text"},
		{name: "ID", field: "identifier"},
		{name: "boolean", field: "enabled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := map[string]interface{}{tt.field: nested}
			result := service.Do(context.Background(), QueryParams{
				Query:     `query($input: ScalarInput!) { echo(input: $input) }`,
				Variables: map[string]interface{}{"input": value},
			})

			require.Len(t, result.Errors, 1)
			assert.Contains(t, result.Errors[0].Message, `Variable "$input"`)
			assert.False(t, executorCalled)
		})
	}
}

func TestDoRejectsCompositeTopLevelScalarVariables(t *testing.T) {
	service := newScalarVariableTestService(t)
	executorCalled := false
	service.Executor = func(gql.ExecuteParams) *gql.Result {
		executorCalled = true
		return nil
	}

	var nested interface{} = "leaf"
	for i := 0; i < 256; i++ {
		nested = map[string]interface{}{"nested": nested}
	}

	tests := []struct {
		name  string
		query string
	}{
		{name: "string", query: `query($value: String!) { echoText(value: $value) }`},
		{name: "ID", query: `query($value: ID!) { echoID(value: $value) }`},
		{name: "boolean", query: `query($value: Boolean!) { echoEnabled(value: $value) }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := service.Do(context.Background(), QueryParams{
				Query:     tt.query,
				Variables: map[string]interface{}{"value": nested},
			})

			require.Len(t, result.Errors, 1)
			assert.Contains(t, result.Errors[0].Message, `Variable "$value"`)
			assert.False(t, executorCalled)
		})
	}
}

func TestDoAcceptsValidScalarVariable(t *testing.T) {
	service := newScalarVariableTestService(t)
	result := service.Do(context.Background(), QueryParams{
		Query: `query($input: ScalarInput!) { echo(input: $input) }`,
		Variables: map[string]interface{}{
			"input": map[string]interface{}{"text": "valid"},
		},
	})

	require.Empty(t, result.Errors)
	assert.Equal(t, map[string]interface{}{"echo": "valid"}, result.Data)
}

func newScalarVariableTestService(t *testing.T) *Service {
	t.Helper()

	inputType := gql.NewInputObject(gql.InputObjectConfig{
		Name: "ScalarInput",
		Fields: gql.InputObjectConfigFieldMap{
			"text":       &gql.InputObjectFieldConfig{Type: gql.String},
			"identifier": &gql.InputObjectFieldConfig{Type: gql.ID},
			"enabled":    &gql.InputObjectFieldConfig{Type: gql.Boolean},
		},
	})
	queryType := gql.NewObject(gql.ObjectConfig{
		Name: "Query",
		Fields: gql.Fields{
			"echo": &gql.Field{
				Type: gql.String,
				Args: gql.FieldConfigArgument{
					"input": &gql.ArgumentConfig{Type: inputType},
				},
				Resolve: func(params gql.ResolveParams) (interface{}, error) {
					input := params.Args["input"].(map[string]interface{})
					return input["text"], nil
				},
			},
			"echoText": &gql.Field{
				Type: gql.String,
				Args: gql.FieldConfigArgument{
					"value": &gql.ArgumentConfig{Type: gql.String},
				},
			},
			"echoID": &gql.Field{
				Type: gql.String,
				Args: gql.FieldConfigArgument{
					"value": &gql.ArgumentConfig{Type: gql.ID},
				},
			},
			"echoEnabled": &gql.Field{
				Type: gql.String,
				Args: gql.FieldConfigArgument{
					"value": &gql.ArgumentConfig{Type: gql.Boolean},
				},
			},
		},
	})
	schema, err := gql.NewSchema(gql.SchemaConfig{Query: queryType})
	require.NoError(t, err)

	service := NewService()
	service.schema = schema
	return service
}
