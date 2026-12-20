package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAnonymizer(t *testing.T) {
	repos := map[string][]PR{
		"acme/widgets": {
			newPR(newReview("bob", "APPROVED", withBody("thanks ann")), newReview("gate", "COMMENTED", asBot())),
			newPR(newReview("bob", "APPROVED")),
		},
		"acme/gears": {newPR(newReview("cy", "APPROVED"))},
	}
	anon := NewAnonymizer(repos)
	cases := []struct {
		name  string
		login string
		want  string
	}{
		{"most active account is first", "ann", "user-1"},
		{"next most active", "bob", "user-2"},
		{"same numbering across repositories", "cy", "user-3"},
		{"bots are numbered separately", "gate", "bot-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, anon.names[tc.login])
		})
	}

	summaries := map[string]Summary{}
	for repo, prs := range repos {
		anon.Apply(prs)
		summaries[repo] = Summarize(prs)
	}
	out, err := json.Marshal(summaries)
	assert.NoError(t, err)
	for _, login := range []string{"ann", "bob", "cy", "gate"} {
		assert.NotContains(t, string(out), `"`+login+`"`)
	}
	assert.Equal(t, classEngage, approvalClass(repos["acme/widgets"][0]), "review text still counts as engagement")
	assert.Equal(t, "bot-1", summaries["acme/widgets"].Bots[0].Name)
}
