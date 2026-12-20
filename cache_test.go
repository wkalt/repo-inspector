package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const repoName = "acme/widgets"

func date(s string) time.Time {
	t, err := time.Parse(dayFormat, s)
	if err != nil {
		panic(err)
	}
	return t
}

func newCache(t *testing.T) *Cache {
	c, err := OpenCache(filepath.Join(t.TempDir(), "nested", "cache.db"))
	require.NoError(t, err)
	t.Cleanup(func() { c.Close() })
	return c
}

func mergedOn(number int, d string) PR {
	pr := newPR(newReview("bob", "APPROVED"))
	pr.Number, pr.MergedAt = number, date(d).Add(15*time.Hour)
	return pr
}

func TestCacheMissing(t *testing.T) {
	now := date("2026-03-20")
	cases := []struct {
		name         string
		stored       []window
		since, until string
		want         []string
	}{
		{"nothing cached", nil, "2026-03-01", "2026-03-10", []string{"2026-03-01 to 2026-03-10"}},
		{"same request again", []window{{date("2026-03-01"), date("2026-03-10")}}, "2026-03-01", "2026-03-10", nil},
		{"narrower request", []window{{date("2026-03-01"), date("2026-03-10")}}, "2026-03-03", "2026-03-05", nil},
		{"window expanded backwards", []window{{date("2026-03-05"), date("2026-03-10")}}, "2026-03-01", "2026-03-10",
			[]string{"2026-03-01 to 2026-03-04"}},
		{"window expanded both ways", []window{{date("2026-03-05"), date("2026-03-10")}}, "2026-03-01", "2026-03-12",
			[]string{"2026-03-01 to 2026-03-04", "2026-03-11 to 2026-03-12"}},
		{"gap between two cached ranges",
			[]window{{date("2026-03-01"), date("2026-03-03")}, {date("2026-03-08"), date("2026-03-10")}},
			"2026-03-01", "2026-03-10", []string{"2026-03-04 to 2026-03-07"}},
		{"today is never covered", []window{{date("2026-03-18"), date("2026-03-20")}}, "2026-03-18", "2026-03-20",
			[]string{"2026-03-20 to 2026-03-20"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCache(t)
			for _, w := range tc.stored {
				require.NoError(t, c.Store(repoName, w, nil, now))
			}
			missing, err := c.Missing(repoName, date(tc.since), date(tc.until))
			require.NoError(t, err)
			var got []string
			for _, w := range missing {
				got = append(got, w.String())
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCacheStoreAndLoad(t *testing.T) {
	c, now := newCache(t), date("2026-03-20")
	w := window{date("2026-03-01"), date("2026-03-10")}
	prs := []PR{mergedOn(2, "2026-03-09"), mergedOn(1, "2026-03-02")}
	require.NoError(t, c.Store(repoName, w, prs, now))
	require.NoError(t, c.Store(repoName, w, prs[:1], now), "storing a PR twice replaces it")

	all, err := c.Load(repoName, w.start, w.end)
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, []int{1, 2}, []int{all[0].Number, all[1].Number})
	assert.Equal(t, "bob", all[0].Reviews[0].Author.Login)
	assert.True(t, all[0].MergedAt.Equal(prs[1].MergedAt))

	part, err := c.Load(repoName, date("2026-03-05"), date("2026-03-10"))
	require.NoError(t, err)
	assert.Len(t, part, 1)

	other, err := c.Load("acme/gears", w.start, w.end)
	require.NoError(t, err)
	assert.Empty(t, other, "repositories are kept apart")
}

func TestCacheForget(t *testing.T) {
	c, now := newCache(t), date("2026-03-20")
	w := window{date("2026-03-01"), date("2026-03-10")}
	require.NoError(t, c.Store(repoName, w, []PR{mergedOn(1, "2026-03-02")}, now))
	require.NoError(t, c.Forget(repoName, date("2026-03-04"), date("2026-03-06")))

	missing, err := c.Missing(repoName, w.start, w.end)
	require.NoError(t, err)
	require.Len(t, missing, 1)
	assert.Equal(t, "2026-03-04 to 2026-03-06", missing[0].String())
	prs, err := c.Load(repoName, w.start, w.end)
	require.NoError(t, err)
	assert.Len(t, prs, 1, "PRs stay until they are refetched")
}

func TestCacheSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	c, err := OpenCache(path)
	require.NoError(t, err)
	w := window{date("2026-03-01"), date("2026-03-02")}
	require.NoError(t, c.Store(repoName, w, []PR{mergedOn(1, "2026-03-02")}, date("2026-03-20")))
	require.NoError(t, c.Close())

	c, err = OpenCache(path)
	require.NoError(t, err)
	defer c.Close()
	missing, err := c.Missing(repoName, w.start, w.end)
	require.NoError(t, err)
	assert.Empty(t, missing)
}
