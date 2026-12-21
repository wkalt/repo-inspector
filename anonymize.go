package main

import "fmt"

/*
Anonymizer replaces account logins with stable pseudonyms such as user-1 and
bot-1, numbered from the most active account down. The same account gets the
same pseudonym in every repository of a run. Repositories become repo-1,
repo-2 and so on, in the order they were given.

This hides names from a reader of the report. It does not protect against
someone who suspects which repository it is and has access to it, who can
match the numbers back to accounts.
*/
type Anonymizer struct {
	names map[string]string
}

func actors(pr PR) []*Actor {
	out := []*Actor{pr.Author, pr.MergedBy}
	for _, r := range pr.Reviews {
		out = append(out, r.Author)
	}
	return out
}

// NewAnonymizer ranks accounts by how often they appear as author, merger or
// reviewer across all the given PRs.
func NewAnonymizer(repos map[string][]PR) *Anonymizer {
	activity, bots := map[string]int{}, map[string]bool{}
	for _, prs := range repos {
		for _, pr := range prs {
			for _, a := range actors(pr) {
				if a == nil || a.Login == "" {
					continue
				}
				activity[a.Login]++
				bots[a.Login] = bots[a.Login] || isBot(a)
			}
		}
	}
	names, users, botCount := map[string]string{}, 0, 0
	for _, c := range ranked(activity, 0) {
		if bots[c.Name] {
			botCount++
			names[c.Name] = fmt.Sprintf("bot-%d", botCount)
			continue
		}
		users++
		names[c.Name] = fmt.Sprintf("user-%d", users)
	}
	return &Anonymizer{names}
}

// actor returns a renamed copy, since one Actor may be shared between fields.
func (a *Anonymizer) actor(in *Actor) *Actor {
	if in == nil || in.Login == "" {
		return in
	}
	return &Actor{Login: a.names[in.Login], Type: in.Type}
}

// Apply renames every account in place. Review text is dropped as well, since
// it can mention people by name.
func (a *Anonymizer) Apply(prs []PR) {
	for i := range prs {
		pr := &prs[i]
		pr.Author, pr.MergedBy = a.actor(pr.Author), a.actor(pr.MergedBy)
		pr.Title = ""
		for j := range pr.Reviews {
			r := &pr.Reviews[j]
			r.Author = a.actor(r.Author)
			if r.Body != "" {
				r.Body = "redacted"
			}
		}
	}
}

// Repos renames the repositories, returning the new order and the same PRs
// under their new names.
func (a *Anonymizer) Repos(order []string, repos map[string][]PR) ([]string, map[string][]PR) {
	names, out := make([]string, len(order)), map[string][]PR{}
	for i, repo := range order {
		names[i] = fmt.Sprintf("repo-%d", i+1)
		out[names[i]] = repos[repo]
	}
	return names, out
}
