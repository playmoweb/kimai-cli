package kimai

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/playmoweb/kimai-cli/internal/output"
)

type ProjectTeamAccess struct {
	ProjectID int  `json:"project_id"`
	TeamID    int  `json:"team_id"`
	Assigned  bool `json:"assigned"`
}

func (c *Client) SetProjectTeamAccess(ctx context.Context, projectID, teamID int, assign bool) (ProjectTeamAccess, error) {
	method := http.MethodPost
	if !assign {
		method = http.MethodDelete
	}
	path := fmt.Sprintf("/teams/%d/projects/%d", teamID, projectID)
	// Both routes return the full team. Verify the assignment, then expose
	// only the affected IDs and status, not unrelated members and projects.
	var team struct {
		ID       int   `json:"id"`
		Projects []Ref `json:"projects"`
	}
	_, err := c.request(ctx, method, path, nil, nil, &team)
	if err != nil {
		return ProjectTeamAccess{}, err
	}
	assigned := slices.ContainsFunc(team.Projects, func(p Ref) bool { return p.ID == projectID })
	if team.ID != teamID || team.Projects == nil || assigned != assign || slices.ContainsFunc(team.Projects, func(p Ref) bool { return p.ID <= 0 }) {
		return ProjectTeamAccess{}, output.Fail("write_unconfirmed", "Kimai n’a pas confirmé l’affectation demandée.", fmt.Sprintf("Vérifiez les équipes du projet #%d dans Kimai.", projectID))
	}
	return ProjectTeamAccess{ProjectID: projectID, TeamID: teamID, Assigned: assigned}, nil
}
