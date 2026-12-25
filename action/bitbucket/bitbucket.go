package bitbucket

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/action/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// APIBaseURL is the Bitbucket Cloud API URL used by Bitbucket Pipelines.
const APIBaseURL = "http://api.bitbucket.org/2.0" //nolint:revive

const pipelinesProxyURL = "http://localhost:29418"

// Bitbucket's limits on annotations.
// https://developer.atlassian.com/cloud/bitbucket/rest/api-group-reports/#api-repositories-workspace-repo-slug-commit-commit-reports-reportid-annotations-post
const (
	maxAnnotationsPerRequest = 100
	maxAnnotationsPerReport  = 1000
)

// Define a struct for the report data
type Report struct {
	Title      string `json:"title"`
	Details    string `json:"details"`
	ReportType string `json:"report_type"`
	Reporter   string `json:"reporter"`
	Result     string `json:"result"`
}

// Annotation represents the structure of a Bitbucket Code Insights annotation.
// https://developer.atlassian.com/cloud/bitbucket/rest/api-group-reports/#api-repositories-workspace-repo-slug-commit-commit-reports-reportid-annotations-post
type Annotation struct {
	ExternalID     string `json:"external_id"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	AnnotationType string `json:"annotation_type"`
	Severity       string `json:"severity"`
	Result         string `json:"result,omitempty"`
	Path           string `json:"path,omitempty"`
	Line           int    `json:"line,omitempty"`
}

func CreateBitbucketReport(checkResponse *v1pb.CheckReleaseResponse) error {
	repoOwner := os.Getenv("BITBUCKET_REPO_OWNER")
	repoSlug := os.Getenv("BITBUCKET_REPO_SLUG")
	commit := os.Getenv("BITBUCKET_COMMIT")
	if repoOwner == "" || repoSlug == "" || commit == "" {
		return errors.Errorf("BITBUCKET_REPO_OWNER, BITBUCKET_REPO_SLUG, and BITBUCKET_COMMIT environment variables must be set")
	}
	client := NewHTTPClient(APIBaseURL)

	reportURL := fmt.Sprintf("%s/repositories/%s/%s/commit/%s/reports/bytebase", APIBaseURL, repoOwner, repoSlug, commit)
	var warningCount, errorCount int
	for _, result := range checkResponse.Results {
		for _, advice := range result.Advices {
			switch advice.Status {
			case v1pb.Advice_WARNING:
				warningCount++
			case v1pb.Advice_ERROR:
				errorCount++
			default:
				continue
			}
		}
	}
	var riskDetail string
	switch checkResponse.RiskLevel {
	case v1pb.RiskLevel_LOW:
		riskDetail = "🟢 Low"
	case v1pb.RiskLevel_MODERATE:
		riskDetail = "🟡 Moderate"
	case v1pb.RiskLevel_HIGH:
		riskDetail = "🔴 High"
	default:
		riskDetail = "⚪ None"
	}
	details := fmt.Sprintf(`• Total Affected Rows: %d
• Overall Risk Level: %s
• Advices Statistics: %d Error(s), %d Warning(s)`, checkResponse.GetAffectedRows(), riskDetail, errorCount, warningCount)
	result := "PASSED"
	if errorCount > 0 {
		result = "FAILED"
	}
	report := Report{
		Title:      "Bytebase SQL Review",
		Details:    details,
		ReportType: "TEST",
		Reporter:   "bytebase",
		Result:     result,
	}
	reportDataBytes, err := json.Marshal(report)
	if err != nil {
		return errors.Wrap(err, "failed to marshal report data")
	}
	reportData := string(reportDataBytes)
	if err := sendPutRequest(client, http.MethodPut, reportURL, reportData); err != nil {
		return err
	}

	var data []Annotation
	count := 0
	for _, result := range checkResponse.Results {
		for _, advice := range result.Advices {
			var severity, res string
			// result: PASSED, FAILED, IGNORED, SKIPPED.
			// severity: HIGH, MEDIUM, LOW, CRITICAL.
			switch advice.Status {
			case v1pb.Advice_WARNING:
				res = "IGNORED"
				severity = "LOW"
			case v1pb.Advice_ERROR:
				res = "FAILED"
				severity = "HIGH"
			default:
				continue
			}
			data = append(data, Annotation{
				ExternalID:     fmt.Sprintf("bytebase-check-%d", count),
				Title:          advice.Title,
				Summary:        advice.Content,
				AnnotationType: "CODE_SMELL",
				Severity:       severity,
				Result:         res,
				Path:           result.File,
				Line:           common.ConvertLineToActionLine(int(advice.GetStartPosition().GetLine())),
			})
			count++
		}
	}
	annotationsURL := fmt.Sprintf("%s/repositories/%s/%s/commit/%s/reports/bytebase/annotations", APIBaseURL, repoOwner, repoSlug, commit)
	return sendAnnotations(client, annotationsURL, data)
}

func sendAnnotations(client *http.Client, annotationsURL string, data []Annotation) error {
	if len(data) > maxAnnotationsPerReport {
		// Keep the errors when not everything fits.
		slices.SortStableFunc(data, func(a, b Annotation) int {
			return severityRank(a) - severityRank(b)
		})
		fmt.Printf("Bitbucket accepts %d annotations per report, %d findings are not annotated\n", maxAnnotationsPerReport, len(data)-maxAnnotationsPerReport)
		data = data[:maxAnnotationsPerReport]
	}
	for batch := range slices.Chunk(data, maxAnnotationsPerRequest) {
		annotationsData, err := json.MarshalIndent(batch, "", "  ")
		if err != nil {
			return errors.Wrapf(err, "error marshaling json")
		}
		if err := sendPutRequest(client, http.MethodPost, annotationsURL, string(annotationsData)); err != nil {
			return err
		}
	}
	return nil
}

func severityRank(a Annotation) int {
	if a.Severity == "HIGH" {
		return 0
	}
	return 1
}

// NewHTTPClient returns the Bitbucket HTTP client. Bitbucket Pipelines reaches
// the public API through its localhost proxy.
func NewHTTPClient(apiURL string) *http.Client {
	if apiURL != APIBaseURL {
		return http.DefaultClient
	}
	proxyURL, err := url.Parse(pipelinesProxyURL)
	if err != nil {
		return http.DefaultClient
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
	}
}

func sendPutRequest(client *http.Client, method, url, data string) error {
	req, err := http.NewRequest(method, url, bytes.NewBufferString(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return errors.Wrapf(err, "failed to create Bitbucket report, status code: %d, and failed to read response body: %v", resp.StatusCode, err)
		}
		return errors.Errorf("failed to create Bitbucket report, status code: %d, response body: %s", resp.StatusCode, string(bodyBytes))
	}
	return nil
}
