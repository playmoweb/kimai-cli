// Package kimai implements personal time tracking, team reports and project budget reads.
package kimai

import (
	"cmp"
	"encoding/json"
	"fmt"
	"time"
	_ "time/tzdata"
)

const LocalTime = "2006-01-02T15:04:05"

type User struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Timezone string `json:"timezone"`
}

type Settings struct {
	DefaultBegin string `json:"defaultBeginTime"`
	Limit        int    `json:"activeEntriesHardLimit"`
	Mode         string `json:"trackingMode"`
}

type Ref struct {
	ID   int    `json:"id"`
	Name string `json:"name,omitempty"`
}

func (r Ref) String() string {
	if r.Name != "" {
		return r.Name
	}
	return fmt.Sprintf("#%d", r.ID)
}

// Kimai serializes relations as either IDs or expanded objects.
func (r *Ref) UnmarshalJSON(b []byte) error {
	type plain Ref
	if len(b) > 0 && b[0] == '{' {
		return json.Unmarshal(b, (*plain)(r))
	}
	return json.Unmarshal(b, &r.ID)
}

type Option struct {
	ParentTitle      string `json:"parentTitle,omitempty"`
	ID               int    `json:"id"`
	Name             string `json:"name"`
	Customer         Ref    `json:"customer,omitzero"`
	Project          Ref    `json:"project,omitzero"`
	GlobalActivities *bool  `json:"globalActivities,omitempty"`
	Visible          *bool  `json:"visible,omitempty"`
	Start            string `json:"start,omitempty"`
	End              string `json:"end,omitempty"`
}

// ProjectBounds preserves a known date if the expanded relation omits the
// other one and the account cannot retrieve the full project.
type ProjectBounds struct {
	Start, End string
	Complete   bool
}

type Entry struct {
	ID             int            `json:"id"`
	User           Ref            `json:"user"`
	Begin          time.Time      `json:"begin"`
	End            time.Time      `json:"end,omitzero"`
	Duration       int            `json:"duration"`
	Elapsed        *int           `json:"elapsed_seconds,omitempty"`
	Project        Ref            `json:"project"`
	ProjectDetails *ProjectBounds `json:"-"`
	Customer       Ref            `json:"customer,omitzero"`
	Activity       Ref            `json:"activity"`
	Description    string         `json:"description"`
	Tags           []string       `json:"tags"`
	Billable       *bool          `json:"billable"`
}

func (e *Entry) UnmarshalJSON(b []byte) error {
	return e.decode(b, false)
}

func (e *Entry) decode(b []byte, team bool) error {
	type plain Entry
	var out plain
	aux := struct {
		*plain
		Begin    string          `json:"begin"`
		End      string          `json:"end"`
		Duration *int            `json:"duration"`
		User     json.RawMessage `json:"user"`
		Project  json.RawMessage `json:"project"`
	}{plain: &out}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	if aux.Duration != nil {
		out.Duration = *aux.Duration
	}
	if len(aux.User) > 0 {
		if team && aux.User[0] == '{' {
			// Expanded Kimai users have an alias and a username, unlike other relations.
			var u struct {
				ID                    int
				Alias, Username, Name string
			}
			if err := json.Unmarshal(aux.User, &u); err != nil {
				return err
			}
			out.User = Ref{ID: u.ID, Name: cmp.Or(u.Alias, u.Name, u.Username)}
		} else if err := json.Unmarshal(aux.User, &out.User); err != nil {
			return err
		}
	}
	if len(aux.Project) > 0 && aux.Project[0] == '{' {
		// An expanded relation can omit date fields. Only explicit bounds
		// (including null) let a report skip the project lookup.
		var pr struct {
			ID       int
			Name     string
			Customer Ref
			Start    json.RawMessage `json:"start"`
			End      json.RawMessage `json:"end"`
		}
		if err := json.Unmarshal(aux.Project, &pr); err != nil {
			return err
		}
		out.Project = Ref{ID: pr.ID, Name: pr.Name}
		out.Customer = pr.Customer
		var bounds ProjectBounds
		hasStart := pr.Start != nil && json.Unmarshal(pr.Start, &bounds.Start) == nil
		hasEnd := pr.End != nil && json.Unmarshal(pr.End, &bounds.End) == nil
		bounds.Complete = hasStart && hasEnd
		if bounds.Complete || bounds.Start != "" || bounds.End != "" {
			out.ProjectDetails = &bounds
		}
	} else if len(aux.Project) > 0 {
		if err := json.Unmarshal(aux.Project, &out.Project); err != nil {
			return err
		}
	}
	if out.ID <= 0 || aux.Begin == "" {
		return fmt.Errorf("saisie sans identifiant ou date de début")
	}
	var err error
	if out.Begin, err = parseTime(aux.Begin); err != nil {
		return err
	}
	if aux.End != "" {
		if out.End, err = parseTime(aux.End); err != nil {
			return err
		}
		if team && (aux.Duration == nil || out.Duration < 0 || out.End.Before(out.Begin)) {
			return fmt.Errorf("durée terminée absente ou invalide")
		}
	}
	if out.Tags == nil {
		out.Tags = []string{}
	}
	*e = Entry(out)
	return nil
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse(LocalTime+"-0700", s)
}

func (e *Entry) Localize(now time.Time) {
	e.Begin = e.Begin.In(now.Location())
	if e.End.IsZero() {
		s := max(0, int(now.Sub(e.Begin).Seconds()))
		e.Elapsed = &s
	} else {
		e.End = e.End.In(now.Location())
	}
}
