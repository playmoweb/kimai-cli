package kimai

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/playmoweb/kimai-cli/internal/output"
)

type ProjectComment struct {
	ID        int    `json:"id"`
	Message   string `json:"message"`
	Pinned    *bool  `json:"pinned"`
	CreatedAt string `json:"createdAt,omitempty"`
	CreatedBy struct {
		ID       int    `json:"id"`
		Username string `json:"username,omitempty"`
	} `json:"createdBy"`
}

func projectCommentsPath(projectID int) string {
	return fmt.Sprintf("/projects/%d/comments", projectID)
}

func (c *Client) ProjectComments(ctx context.Context, projectID int) ([]ProjectComment, error) {
	var comments []ProjectComment
	_, err := c.request(ctx, http.MethodGet, projectCommentsPath(projectID), nil, nil, &comments)
	if err != nil {
		return nil, err
	}
	for _, comment := range comments {
		if comment.ID <= 0 || comment.Pinned == nil {
			return nil, output.Fail("invalid_response", "Commentaire de projet incomplet.", "Vérifiez les commentaires dans Kimai.")
		}
	}
	return comments, nil
}

func (c *Client) AddProjectComment(ctx context.Context, projectID int, message string, pinned bool) (ProjectComment, error) {
	body := struct {
		Message string `json:"message"`
		Pinned  bool   `json:"pinned,omitempty"`
	}{message, pinned}
	var result ProjectComment
	if _, err := c.request(ctx, http.MethodPost, projectCommentsPath(projectID), nil, body, &result); err != nil {
		return ProjectComment{}, err
	}
	hint := fmt.Sprintf("Relisez les commentaires avec kimai project comment list %d.", projectID)
	if result.ID <= 0 || result.Pinned == nil {
		return result, output.Fail("creation_unconfirmed", "Kimai a renvoyé un commentaire incomplet.", hint)
	}
	if result.Message != message || *result.Pinned != pinned {
		err := output.Fail("write_mismatch", "Le commentaire renvoyé par Kimai diffère du commentaire demandé.", hint)
		err.Data = result
		return result, err
	}
	return result, nil
}

// Kimai only offers a toggle. Read the current state and issue at most one
// PATCH; a second toggle after a lost response could undo the user's change.
func (c *Client) SetProjectCommentPinned(ctx context.Context, projectID, commentID int, pinned bool) (ProjectComment, error) {
	comments, err := c.ProjectComments(ctx, projectID)
	if err != nil {
		return ProjectComment{}, err
	}
	idx := slices.IndexFunc(comments, func(comment ProjectComment) bool { return comment.ID == commentID })
	if idx < 0 {
		return ProjectComment{}, output.Fail("not_found", fmt.Sprintf("Commentaire #%d introuvable sur le projet #%d.", commentID, projectID), "Vérifiez l’identifiant du commentaire.")
	}
	if *comments[idx].Pinned == pinned {
		return comments[idx], nil
	}
	var result ProjectComment
	path := fmt.Sprintf("%s/%d/pin", projectCommentsPath(projectID), commentID)
	_, err = c.request(ctx, http.MethodPatch, path, nil, nil, &result)
	if err == nil && (result.ID != commentID || result.Pinned == nil || *result.Pinned != pinned) {
		err = output.Fail("write_unconfirmed", "Kimai n’a pas confirmé l’état demandé du commentaire.", fmt.Sprintf("Relisez les commentaires avec kimai project comment list %d.", projectID))
	}
	return result, err
}

func (c *Client) DeleteProjectComment(ctx context.Context, projectID, commentID int) error {
	path := fmt.Sprintf("%s/%d", projectCommentsPath(projectID), commentID)
	_, err := c.request(ctx, http.MethodDelete, path, nil, nil, nil)
	return err
}
