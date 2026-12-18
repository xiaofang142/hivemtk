package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPushMessageRequestAccountIDAcceptsStringAndNumber(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{name: "number", body: `{"platform":"web_embed","account_id":31}`, want: "31"},
		{name: "string", body: `{"platform":"web_embed","account_id":"31"}`, want: "31"},
		{name: "null", body: `{"platform":"web_embed","account_id":null}`, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req PushMessageRequest
			require.NoError(t, json.Unmarshal([]byte(tc.body), &req))
			assert.Equal(t, tc.want, req.AccountID)
		})
	}
	var req PushMessageRequest
	assert.Error(t, json.Unmarshal([]byte(`{"account_id":true}`), &req))
	assert.Error(t, json.Unmarshal([]byte(`{"account_id":{"value":31}}`), &req))
}
