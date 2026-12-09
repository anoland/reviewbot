package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// GitFlavor represents the type of git forge / service.
type GitFlavor string

const (
	FlavorAuto     GitFlavor = "auto"
	FlavorGitHub   GitFlavor = "github"
	FlavorForgejo  GitFlavor = "forgejo"
	FlavorGitea    GitFlavor = "gitea"
	FlavorGitLab   GitFlavor = "gitlab"
	FlavorBitbucket GitFlavor = "bitbucket"
)

// ParseGitFlavor normalizes a string into a GitFlavor.
func ParseGitFlavor(flavorStr, serverURL string) GitFlavor {
	f := strings.ToLower(strings.TrimSpace(flavorStr))
	switch f {
	case "github", "gh":
		return FlavorGitHub
	case "forgejo":
		return FlavorForgejo
	case "gitea":
		return FlavorGitea
	case "gitlab", "gl":
		return FlavorGitLab
	case "bitbucket", "atlassian", "stash":
		return FlavorBitbucket
	case "auto", "":
		s := strings.ToLower(serverURL)
		if strings.Contains(s, "github.com") || s == "" {
			return FlavorGitHub
		}
		if strings.Contains(s, "gitlab") {
			return FlavorGitLab
		}
		if strings.Contains(s, "bitbucket") || strings.Contains(s, "atlassian") {
			return FlavorBitbucket
		}
		return FlavorForgejo
	default:
		return GitFlavor(f)
	}
}

type ForgejoClient interface {
	GetPRDiff(owner, repo string, prNumber int) (string, error)
	GetCommitDiff(owner, repo, ref string) (string, error)
	GetPRFileContent(owner, repo, ref, filepath string) (string, error)
	PostPRComment(owner, repo string, prNumber int, body string) error
	PostPRInlineComment(owner, repo string, prNumber int, body, commitSHA, filepath string, line int) error
	GetPRComments(owner, repo string, prNumber int) ([]PRComment, error)
	GetFlavor() GitFlavor
}

type PRComment struct {
	ID       int64  `json:"id"`
	Body     string `json:"body"`
	User     User   `json:"user"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	ReviewID int64  `json:"pull_request_review_id,omitempty"`
}

type User struct {
	Username string `json:"username"`
	Login    string `json:"login"`
}

type HTTPForgejoClient struct {
	BaseURL    string
	Token      string
	Flavor     GitFlavor
	HTTPClient *http.Client
}

func NewForgejoClient(baseURL, token string, flavor ...string) *HTTPForgejoClient {
	baseURL = strings.TrimRight(baseURL, "/")

	var flavorStr string
	if len(flavor) > 0 {
		flavorStr = flavor[0]
	}

	detectedFlavor := ParseGitFlavor(flavorStr, baseURL)
	if detectedFlavor == FlavorGitHub && !strings.Contains(baseURL, "api.github.com") && (baseURL == "" || strings.Contains(baseURL, "github.com")) {
		baseURL = "https://api.github.com"
	}

	return &HTTPForgejoClient{
		BaseURL:    baseURL,
		Token:      token,
		Flavor:     detectedFlavor,
		HTTPClient: &http.Client{},
	}
}

func (c *HTTPForgejoClient) GetFlavor() GitFlavor {
	return c.Flavor
}

func (c *HTTPForgejoClient) isGitHub() bool {
	return c.Flavor == FlavorGitHub
}

func (c *HTTPForgejoClient) doRequest(req *http.Request) ([]byte, error) {
	if c.Token != "" {
		if c.isGitHub() {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		} else {
			req.Header.Set("Authorization", "token "+c.Token)
		}
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("API request failed with status %d: %s", resp.StatusCode, string(body))
	}

	return body, nil
}

func (c *HTTPForgejoClient) GetPRDiff(owner, repo string, prNumber int) (string, error) {
	var url string
	if c.isGitHub() {
		url = fmt.Sprintf("%s/repos/%s/%s/pulls/%d", c.BaseURL, owner, repo, prNumber)
	} else {
		url = fmt.Sprintf("%s/api/v1/repos/%s/%s/pulls/%d.diff", c.BaseURL, owner, repo, prNumber)
	}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	if c.isGitHub() {
		req.Header.Set("Accept", "application/vnd.github.v3.diff")
	}

	bytesResp, err := c.doRequest(req)
	if err != nil {
		return "", err
	}
	return string(bytesResp), nil
}

func (c *HTTPForgejoClient) GetCommitDiff(owner, repo, ref string) (string, error) {
	var url string
	if c.isGitHub() {
		url = fmt.Sprintf("%s/repos/%s/%s/commits/%s", c.BaseURL, owner, repo, ref)
	} else {
		url = fmt.Sprintf("%s/api/v1/repos/%s/%s/git/commits/%s.diff", c.BaseURL, owner, repo, ref)
	}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	if c.isGitHub() {
		req.Header.Set("Accept", "application/vnd.github.v3.diff")
	}

	bytesResp, err := c.doRequest(req)
	if err != nil && !c.isGitHub() {
		// Fall back to /commits/{ref}.diff if /git/commits/{ref}.diff is not available on older Forgejo
		fallbackURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/commits/%s.diff", c.BaseURL, owner, repo, ref)
		fallbackReq, fallbackErr := http.NewRequest("GET", fallbackURL, nil)
		if fallbackErr == nil {
			if fbBytes, fbErr := c.doRequest(fallbackReq); fbErr == nil {
				return string(fbBytes), nil
			}
		}
		return "", err
	}
	return string(bytesResp), nil
}

func (c *HTTPForgejoClient) GetPRFileContent(owner, repo, ref, filepath string) (string, error) {
	var url string
	if c.isGitHub() {
		url = fmt.Sprintf("%s/repos/%s/%s/contents/%s?ref=%s", c.BaseURL, owner, repo, filepath, ref)
	} else {
		url = fmt.Sprintf("%s/api/v1/repos/%s/%s/raw/%s/%s", c.BaseURL, owner, repo, ref, filepath)
	}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	if c.isGitHub() {
		req.Header.Set("Accept", "application/vnd.github.v3.raw")
	}

	bytesResp, err := c.doRequest(req)
	if err != nil {
		return "", err
	}
	return string(bytesResp), nil
}

func (c *HTTPForgejoClient) PostPRComment(owner, repo string, prNumber int, body string) error {
	var url string
	if c.isGitHub() {
		url = fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments", c.BaseURL, owner, repo, prNumber)
	} else {
		url = fmt.Sprintf("%s/api/v1/repos/%s/%s/issues/%d/comments", c.BaseURL, owner, repo, prNumber)
	}

	payload := map[string]string{"body": body}
	jsonBytes, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	_, err = c.doRequest(req)
	return err
}

type createReviewCommentReq struct {
	Body     string `json:"body"`
	Path     string `json:"path"`
	NewLine  int    `json:"new_position,omitempty"` // Forgejo / Gitea
	Line     int    `json:"line,omitempty"`         // GitHub
	Side     string `json:"side,omitempty"`         // GitHub
	CommitID string `json:"commit_id"`
}

func (c *HTTPForgejoClient) PostPRInlineComment(owner, repo string, prNumber int, body, commitSHA, filepath string, line int) error {
	var url string
	if c.isGitHub() {
		url = fmt.Sprintf("%s/repos/%s/%s/pulls/%d/comments", c.BaseURL, owner, repo, prNumber)
	} else {
		url = fmt.Sprintf("%s/api/v1/repos/%s/%s/pulls/%d/reviews/comments", c.BaseURL, owner, repo, prNumber)
	}

	payload := createReviewCommentReq{
		Body:     body,
		Path:     filepath,
		CommitID: commitSHA,
	}
	if c.isGitHub() {
		payload.Line = line
		payload.Side = "RIGHT"
	} else {
		payload.NewLine = line
	}

	jsonBytes, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	_, err = c.doRequest(req)
	return err
}

func (c *HTTPForgejoClient) GetPRComments(owner, repo string, prNumber int) ([]PRComment, error) {
	var url string
	if c.isGitHub() {
		url = fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments", c.BaseURL, owner, repo, prNumber)
	} else {
		url = fmt.Sprintf("%s/api/v1/repos/%s/%s/issues/%d/comments", c.BaseURL, owner, repo, prNumber)
	}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	bytesResp, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}

	var comments []PRComment
	if err := json.Unmarshal(bytesResp, &comments); err != nil {
		return nil, err
	}

	return comments, nil
}
