package cluster

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// A service's labels, annotations and env as a map or Compose's list. A
// label without = is an error; an env KEY alone is ${KEY}.
func TestKeyValuesUnmarshal(t *testing.T) {
	var s Services
	require.NoError(t, yaml.Unmarshal([]byte("api: { image: a, labels: { tier: backend } }\nweb: { image: w, labels: [tier=frontend, team=shop], annotations: [owner=me] }\n"), &s))
	assert.Equal(t, KeyValues{"tier": "backend"}, s[0].Labels)
	assert.Equal(t, KeyValues{"tier": "frontend", "team": "shop"}, s[1].Labels)
	assert.Equal(t, KeyValues{"owner": "me"}, s[1].Annotations)

	// env too, the app's and an init's; a value keeps its own =.
	var e Services
	require.NoError(t, yaml.Unmarshal([]byte("api:\n  image: a\n  env: [\"DB_URL=postgres://db?sslmode=off\", EMPTY=, API_TOKEN]\n  init: [{ command: [migrate], env: [STEP=1] }]\n"), &e))
	assert.Equal(t, EnvVars{"DB_URL": "postgres://db?sslmode=off", "EMPTY": "", "API_TOKEN": "${API_TOKEN}"}, e[0].Deploy.Env)
	assert.Equal(t, EnvVars{"STEP": "1"}, e[0].Deploy.Init[0].Env)

	var noKey EnvVars
	assert.ErrorContains(t, yaml.Unmarshal([]byte("[=x]"), &noKey), "write key=value")

	var bad KeyValues
	assert.ErrorContains(t, yaml.Unmarshal([]byte("[tier]"), &bad), "write key=value")
}
