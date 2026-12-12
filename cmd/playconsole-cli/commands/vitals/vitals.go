package vitals

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"google.golang.org/api/googleapi"
	playdeveloperreporting "google.golang.org/api/playdeveloperreporting/v1beta1"

	"github.com/AndroidPoet/playconsole-cli/internal/api"
	"github.com/AndroidPoet/playconsole-cli/internal/cli"
	"github.com/AndroidPoet/playconsole-cli/internal/output"
)

var VitalsCmd = &cobra.Command{
	Use:   "vitals",
	Short: "View app vitals (crashes, ANRs, performance)",
	Long: `Access Android vitals data including crash rates, ANR rates,
and other performance metrics from Play Developer Reporting API.

This helps you monitor your app's technical quality and stability.`,
}

var crashesCmd = &cobra.Command{
	Use:   "crashes",
	Short: "View crash rate metrics",
	RunE:  runCrashes,
}

var anrCmd = &cobra.Command{
	Use:   "anr",
	Short: "View ANR (Application Not Responding) rate metrics",
	RunE:  runANR,
}

var overviewCmd = &cobra.Command{
	Use:   "overview",
	Short: "View vitals overview",
	RunE:  runOverview,
}

var slowStartCmd = &cobra.Command{
	Use:   "slow-start",
	Short: "View slow startup rate metrics",
	Long:  "View the percentage of user sessions with slow app startup times.",
	RunE:  runSlowStart,
}

var slowRenderingCmd = &cobra.Command{
	Use:   "slow-rendering",
	Short: "View slow rendering rate metrics",
	Long:  "View the percentage of user sessions with slow frame rendering.",
	RunE:  runSlowRendering,
}

var wakeupsCmd = &cobra.Command{
	Use:   "wakeups",
	Short: "View excessive wakeup rate metrics",
	Long:  "View the rate of excessive wakeup alarms causing battery drain.",
	RunE:  runWakeups,
}

var wakelocksCmd = &cobra.Command{
	Use:   "wakelocks",
	Short: "View stuck background wakelock rate metrics",
	Long:  "View the rate of stuck background wakelocks draining battery.",
	RunE:  runWakelocks,
}

var memoryCmd = &cobra.Command{
	Use:   "memory",
	Short: "View low memory killer (LMK) rate metrics",
	Long:  "View the rate of low memory killer events affecting your app.",
	RunE:  runMemory,
}

var errorsCmd = &cobra.Command{
	Use:   "errors",
	Short: "View error counts and issues",
	Long:  "View aggregated error counts from the Play Developer Reporting API.",
	RunE:  runErrors,
}

var errorsIssuesCmd = &cobra.Command{
	Use:   "issues",
	Short: "List error issues (grouped errors)",
	RunE:  runErrorIssues,
}

var (
	days int
)

const (
	reportingTimeZone   = "America/Los_Angeles"
	distinctUsersMetric = "distinctUsers"
	dailyAggregation    = "DAILY"
	issuesTimeZone      = "UTC"
)

// errNoData is returned when a metric set query succeeds but carries no rows
// or values for the requested window.
var errNoData = errors.New("no vitals data returned")

func init() {
	daysCommands := []*cobra.Command{
		crashesCmd, anrCmd, overviewCmd,
		slowStartCmd, slowRenderingCmd, wakeupsCmd,
		wakelocksCmd, memoryCmd, errorsCmd, errorsIssuesCmd,
	}
	for _, cmd := range daysCommands {
		cmd.Flags().IntVar(&days, "days", 28, "number of days to query (7, 28, or custom)")
	}

	errorsCmd.AddCommand(errorsIssuesCmd)

	VitalsCmd.AddCommand(crashesCmd)
	VitalsCmd.AddCommand(anrCmd)
	VitalsCmd.AddCommand(overviewCmd)
	VitalsCmd.AddCommand(slowStartCmd)
	VitalsCmd.AddCommand(slowRenderingCmd)
	VitalsCmd.AddCommand(wakeupsCmd)
	VitalsCmd.AddCommand(wakelocksCmd)
	VitalsCmd.AddCommand(memoryCmd)
	VitalsCmd.AddCommand(errorsCmd)
}

type CrashRateInfo struct {
	CrashRate     float64 `json:"crash_rate"`
	CrashRate7d   float64 `json:"crash_rate_7d,omitempty"`
	CrashRate28d  float64 `json:"crash_rate_28d,omitempty"`
	DistinctUsers float64 `json:"distinct_users,omitempty"`
	Period        string  `json:"period"`
}

type ANRRateInfo struct {
	ANRRate              float64 `json:"anr_rate"`
	ANRRate7d            float64 `json:"anr_rate_7d,omitempty"`
	ANRRate28d           float64 `json:"anr_rate_28d,omitempty"`
	UserPerceivedANRRate float64 `json:"user_perceived_anr_rate,omitempty"`
	DistinctUsers        float64 `json:"distinct_users,omitempty"`
	Period               string  `json:"period"`
}

type VitalsOverview struct {
	PackageName   string  `json:"package_name"`
	CrashRate     float64 `json:"crash_rate"`
	ANRRate       float64 `json:"anr_rate"`
	SlowStartRate float64 `json:"slow_start_rate,omitempty"`
	Period        string  `json:"period"`
}

type SlowStartInfo struct {
	SlowStartRate    float64 `json:"slow_start_rate"`
	SlowStartRate7d  float64 `json:"slow_start_rate_7d,omitempty"`
	SlowStartRate28d float64 `json:"slow_start_rate_28d,omitempty"`
	DistinctUsers    float64 `json:"distinct_users,omitempty"`
	Period           string  `json:"period"`
}

type SlowRenderingInfo struct {
	SlowRenderingRate20Fps    float64 `json:"slow_rendering_rate_20_fps,omitempty"`
	SlowRenderingRate20Fps7d  float64 `json:"slow_rendering_rate_20_fps_7d,omitempty"`
	SlowRenderingRate20Fps28d float64 `json:"slow_rendering_rate_20_fps_28d,omitempty"`
	SlowRenderingRate30Fps    float64 `json:"slow_rendering_rate_30_fps,omitempty"`
	SlowRenderingRate30Fps7d  float64 `json:"slow_rendering_rate_30_fps_7d,omitempty"`
	SlowRenderingRate30Fps28d float64 `json:"slow_rendering_rate_30_fps_28d,omitempty"`
	DistinctUsers             float64 `json:"distinct_users,omitempty"`
	Period                    string  `json:"period"`
}

type WakeupInfo struct {
	ExcessiveWakeupRate    float64 `json:"excessive_wakeup_rate"`
	ExcessiveWakeupRate7d  float64 `json:"excessive_wakeup_rate_7d,omitempty"`
	ExcessiveWakeupRate28d float64 `json:"excessive_wakeup_rate_28d,omitempty"`
	DistinctUsers          float64 `json:"distinct_users,omitempty"`
	Period                 string  `json:"period"`
}

type WakelockInfo struct {
	StuckBgWakelockRate    float64 `json:"stuck_bg_wakelock_rate"`
	StuckBgWakelockRate7d  float64 `json:"stuck_bg_wakelock_rate_7d,omitempty"`
	StuckBgWakelockRate28d float64 `json:"stuck_bg_wakelock_rate_28d,omitempty"`
	DistinctUsers          float64 `json:"distinct_users,omitempty"`
	Period                 string  `json:"period"`
}

type MemoryInfo struct {
	UserPerceivedLmkRate    float64 `json:"user_perceived_lmk_rate"`
	UserPerceivedLmkRate7d  float64 `json:"user_perceived_lmk_rate_7d,omitempty"`
	UserPerceivedLmkRate28d float64 `json:"user_perceived_lmk_rate_28d,omitempty"`
	DistinctUsers           float64 `json:"distinct_users,omitempty"`
	Period                  string  `json:"period"`
}

type ErrorInfo struct {
	ErrorReportCount float64            `json:"error_report_count"`
	DistinctUsers    float64            `json:"distinct_users,omitempty"`
	ByType           map[string]float64 `json:"by_type,omitempty"`
	Period           string             `json:"period"`
}

func runCrashes(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := queryCrashMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(CrashRateInfo{
		CrashRate:     metrics["crashRate"],
		CrashRate7d:   metrics["crashRate7dUserWeighted"],
		CrashRate28d:  metrics["crashRate28dUserWeighted"],
		DistinctUsers: metrics["distinctUsers"],
		Period:        periodLabel(),
	})
}

func runANR(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := queryANRMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(ANRRateInfo{
		ANRRate:              metrics["anrRate"],
		ANRRate7d:            metrics["anrRate7dUserWeighted"],
		ANRRate28d:           metrics["anrRate28dUserWeighted"],
		UserPerceivedANRRate: metrics["userPerceivedAnrRate"],
		DistinctUsers:        metrics["distinctUsers"],
		Period:               periodLabel(),
	})
}

func runOverview(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	crashMetrics, err := optionalMetrics("crash rate", client, ctx, queryCrashMetrics)
	if err != nil {
		return err
	}
	anrMetrics, err := optionalMetrics("ANR rate", client, ctx, queryANRMetrics)
	if err != nil {
		return err
	}
	slowStartMetrics, err := optionalMetrics("slow start rate", client, ctx, querySlowStartMetrics)
	if err != nil {
		return err
	}

	return output.Print(VitalsOverview{
		PackageName:   cli.GetPackageName(),
		CrashRate:     crashMetrics["crashRate"],
		ANRRate:       anrMetrics["anrRate"],
		SlowStartRate: slowStartMetrics["slowStartRate"],
		Period:        periodLabel(),
	})
}

func runSlowStart(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := querySlowStartMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(SlowStartInfo{
		SlowStartRate:    metrics["slowStartRate"],
		SlowStartRate7d:  metrics["slowStartRate7dUserWeighted"],
		SlowStartRate28d: metrics["slowStartRate28dUserWeighted"],
		DistinctUsers:    metrics["distinctUsers"],
		Period:           periodLabel(),
	})
}

func runSlowRendering(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := querySlowRenderingMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(SlowRenderingInfo{
		SlowRenderingRate20Fps:    metrics["slowRenderingRate20Fps"],
		SlowRenderingRate20Fps7d:  metrics["slowRenderingRate20Fps7dUserWeighted"],
		SlowRenderingRate20Fps28d: metrics["slowRenderingRate20Fps28dUserWeighted"],
		SlowRenderingRate30Fps:    metrics["slowRenderingRate30Fps"],
		SlowRenderingRate30Fps7d:  metrics["slowRenderingRate30Fps7dUserWeighted"],
		SlowRenderingRate30Fps28d: metrics["slowRenderingRate30Fps28dUserWeighted"],
		DistinctUsers:             metrics["distinctUsers"],
		Period:                    periodLabel(),
	})
}

func runWakeups(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := queryWakeupMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(WakeupInfo{
		ExcessiveWakeupRate:    metrics["excessiveWakeupRate"],
		ExcessiveWakeupRate7d:  metrics["excessiveWakeupRate7dUserWeighted"],
		ExcessiveWakeupRate28d: metrics["excessiveWakeupRate28dUserWeighted"],
		DistinctUsers:          metrics["distinctUsers"],
		Period:                 periodLabel(),
	})
}

func runWakelocks(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := queryWakelockMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(WakelockInfo{
		StuckBgWakelockRate:    metrics["stuckBgWakelockRate"],
		StuckBgWakelockRate7d:  metrics["stuckBgWakelockRate7dUserWeighted"],
		StuckBgWakelockRate28d: metrics["stuckBgWakelockRate28dUserWeighted"],
		DistinctUsers:          metrics["distinctUsers"],
		Period:                 periodLabel(),
	})
}

func runMemory(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	metrics, err := queryMemoryMetrics(client, ctx)
	if err != nil {
		return err
	}

	return output.Print(MemoryInfo{
		UserPerceivedLmkRate:    metrics["userPerceivedLmkRate"],
		UserPerceivedLmkRate7d:  metrics["userPerceivedLmkRate7dUserWeighted"],
		UserPerceivedLmkRate28d: metrics["userPerceivedLmkRate28dUserWeighted"],
		DistinctUsers:           metrics["distinctUsers"],
		Period:                  periodLabel(),
	})
}

func runErrors(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	info, err := queryErrorCounts(client, ctx)
	if errors.Is(err, errNoData) {
		output.PrintInfo("No error reports for %s", periodLabel())
		return output.Print(ErrorInfo{Period: periodLabel()})
	}
	if err != nil {
		return err
	}

	return output.Print(info)
}

func runErrorIssues(cmd *cobra.Command, args []string) error {
	client, ctx, cancel, err := reportingContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()

	start, end, err := dateWindow()
	if err != nil {
		return err
	}

	call := client.Vitals().Errors.Issues.Search(client.AppName()).
		IntervalStartTimeYear(int64(start.Year())).
		IntervalStartTimeMonth(int64(start.Month())).
		IntervalStartTimeDay(int64(start.Day())).
		IntervalStartTimeTimeZoneId(issuesTimeZone).
		IntervalEndTimeYear(int64(end.Year())).
		IntervalEndTimeMonth(int64(end.Month())).
		IntervalEndTimeDay(int64(end.Day())).
		IntervalEndTimeTimeZoneId(issuesTimeZone)

	type IssueInfo struct {
		Name         string `json:"name"`
		Type         string `json:"type"`
		Cause        string `json:"cause,omitempty"`
		FirstVersion string `json:"first_version,omitempty"`
	}

	result := make([]IssueInfo, 0)
	err = call.Pages(ctx, func(resp *playdeveloperreporting.GooglePlayDeveloperReportingV1beta1SearchErrorIssuesResponse) error {
		for _, issue := range resp.ErrorIssues {
			info := IssueInfo{
				Name: issue.Name,
				Type: issue.Type,
			}
			if issue.Cause != "" {
				info.Cause = issue.Cause
			}
			if issue.FirstAppVersion != nil {
				info.FirstVersion = fmt.Sprintf("%d", issue.FirstAppVersion.VersionCode)
			}
			result = append(result, info)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to list error issues: %w", err)
	}

	if len(result) == 0 {
		output.PrintInfo("No error issues found for %s", periodLabel())
	}

	return output.Print(result)
}

func reportingContext(cmd *cobra.Command) (*api.ReportingClient, context.Context, context.CancelFunc, error) {
	if err := cli.RequirePackage(cmd); err != nil {
		return nil, nil, nil, err
	}

	client, err := api.NewReportingClient(cli.GetPackageName(), 60*time.Second)
	if err != nil {
		return nil, nil, nil, err
	}

	ctx, cancel := client.Context()
	return client, ctx, cancel, nil
}

func queryCrashMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/crashRateMetricSet", client.AppName())
	set, err := client.Vitals().Crashrate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read crashRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QueryCrashRateMetricSetRequest{
		Metrics:      []string{"crashRate", "crashRate7dUserWeighted", "crashRate28dUserWeighted", "distinctUsers"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Crashrate.Query(name, req).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to query crash rate metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func queryANRMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/anrRateMetricSet", client.AppName())
	set, err := client.Vitals().Anrrate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read anrRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QueryAnrRateMetricSetRequest{
		Metrics:      []string{"anrRate", "anrRate7dUserWeighted", "anrRate28dUserWeighted", "userPerceivedAnrRate", "distinctUsers"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Anrrate.Query(name, req).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to query ANR metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func querySlowStartMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/slowStartRateMetricSet", client.AppName())
	set, err := client.Vitals().Slowstartrate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read slowStartRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QuerySlowStartRateMetricSetRequest{
		Metrics:      []string{"slowStartRate", "slowStartRate7dUserWeighted", "slowStartRate28dUserWeighted", "distinctUsers"},
		Dimensions:   []string{"startType"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Slowstartrate.Query(name, req).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to query slow start metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func querySlowRenderingMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/slowRenderingRateMetricSet", client.AppName())
	set, err := client.Vitals().Slowrenderingrate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read slowRenderingRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QuerySlowRenderingRateMetricSetRequest{
		Metrics: []string{
			"slowRenderingRate20Fps",
			"slowRenderingRate20Fps7dUserWeighted",
			"slowRenderingRate20Fps28dUserWeighted",
			"slowRenderingRate30Fps",
			"slowRenderingRate30Fps7dUserWeighted",
			"slowRenderingRate30Fps28dUserWeighted",
			"distinctUsers",
		},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Slowrenderingrate.Query(name, req).Context(ctx).Do()
	if err != nil {
		var apiErr *googleapi.Error
		if errors.As(err, &apiErr) && apiErr.Code == http.StatusForbidden && strings.Contains(apiErr.Message, "only accessible to games") {
			return nil, fmt.Errorf("slow rendering metrics are only available for apps published in a Games category: %w", err)
		}
		return nil, fmt.Errorf("failed to query slow rendering metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func queryWakeupMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/excessiveWakeupRateMetricSet", client.AppName())
	set, err := client.Vitals().Excessivewakeuprate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read excessiveWakeupRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QueryExcessiveWakeupRateMetricSetRequest{
		Metrics:      []string{"excessiveWakeupRate", "excessiveWakeupRate7dUserWeighted", "excessiveWakeupRate28dUserWeighted", "distinctUsers"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Excessivewakeuprate.Query(name, req).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to query excessive wakeup metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func queryWakelockMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/stuckBackgroundWakelockRateMetricSet", client.AppName())
	set, err := client.Vitals().Stuckbackgroundwakelockrate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read stuckBackgroundWakelockRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QueryStuckBackgroundWakelockRateMetricSetRequest{
		Metrics:      []string{"stuckBgWakelockRate", "stuckBgWakelockRate7dUserWeighted", "stuckBgWakelockRate28dUserWeighted", "distinctUsers"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Stuckbackgroundwakelockrate.Query(name, req).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to query stuck wakelock metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func queryMemoryMetrics(client *api.ReportingClient, ctx context.Context) (map[string]float64, error) {
	name := fmt.Sprintf("%s/lmkRateMetricSet", client.AppName())
	set, err := client.Vitals().Lmkrate.Get(name).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to read lmkRateMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return nil, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QueryLmkRateMetricSetRequest{
		Metrics:      []string{"userPerceivedLmkRate", "userPerceivedLmkRate7dUserWeighted", "userPerceivedLmkRate28dUserWeighted", "distinctUsers"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Lmkrate.Query(name, req).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("failed to query LMK metrics: %w", err)
	}

	return summarizeRows(resp.Rows)
}

func queryErrorCounts(client *api.ReportingClient, ctx context.Context) (ErrorInfo, error) {
	name := fmt.Sprintf("%s/errorCountMetricSet", client.AppName())
	set, err := client.Vitals().Errors.Counts.Get(name).Context(ctx).Do()
	if err != nil {
		return ErrorInfo{}, fmt.Errorf("failed to read errorCountMetricSet freshness: %w", err)
	}
	spec, err := timelineSpec(set.FreshnessInfo)
	if err != nil {
		return ErrorInfo{}, err
	}

	req := &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1QueryErrorCountMetricSetRequest{
		Metrics:      []string{"errorReportCount", "distinctUsers"},
		Dimensions:   []string{"reportType"},
		TimelineSpec: spec,
	}

	resp, err := client.Vitals().Errors.Counts.Query(name, req).Context(ctx).Do()
	if err != nil {
		return ErrorInfo{}, fmt.Errorf("failed to query error count metrics: %w", err)
	}

	return summarizeErrorCounts(resp.Rows)
}

// dateWindow returns the [start, end) day window for the configured --days,
// aligned to midnight in the reporting time zone.
func dateWindow() (time.Time, time.Time, error) {
	if days < 1 {
		days = 1
	}

	loc, err := time.LoadLocation(reportingTimeZone)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("failed to load time zone %s: %w", reportingTimeZone, err)
	}

	now := time.Now().In(loc)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	start := end.AddDate(0, 0, -days)
	return start, end, nil
}

type freshnessInfo = playdeveloperreporting.GooglePlayDeveloperReportingV1beta1FreshnessInfo

func timelineSpec(freshness *freshnessInfo) (*playdeveloperreporting.GooglePlayDeveloperReportingV1beta1TimelineSpec, error) {
	start, end, err := dateWindow()
	if err != nil {
		return nil, err
	}

	if latest := latestDailyEnd(freshness, end.Location()); !latest.IsZero() && latest.Before(end) {
		end = latest
		start = end.AddDate(0, 0, -days)
	}

	return &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1TimelineSpec{
		AggregationPeriod: dailyAggregation,
		StartTime:         dateTime(start),
		EndTime:           dateTime(end),
	}, nil
}

func latestDailyEnd(freshness *freshnessInfo, loc *time.Location) time.Time {
	if freshness == nil {
		return time.Time{}
	}
	for _, f := range freshness.Freshnesses {
		if f == nil || f.AggregationPeriod != dailyAggregation || f.LatestEndTime == nil {
			continue
		}
		t := f.LatestEndTime
		return time.Date(int(t.Year), time.Month(t.Month), int(t.Day), 0, 0, 0, 0, loc)
	}
	return time.Time{}
}

func dateTime(t time.Time) *playdeveloperreporting.GoogleTypeDateTime {
	return &playdeveloperreporting.GoogleTypeDateTime{
		Year:  int64(t.Year()),
		Month: int64(t.Month()),
		Day:   int64(t.Day()),
		TimeZone: &playdeveloperreporting.GoogleTypeTimeZone{
			Id: reportingTimeZone,
		},
	}
}

// optionalMetrics runs a metric query and turns a no-data result into an
// empty metric map so that a combined view can still be rendered; other
// errors are passed through.
func optionalMetrics(
	label string,
	client *api.ReportingClient,
	ctx context.Context,
	query func(*api.ReportingClient, context.Context) (map[string]float64, error),
) (map[string]float64, error) {
	metrics, err := query(client, ctx)
	if errors.Is(err, errNoData) {
		output.PrintWarning("No %s data for %s; reporting as zero", label, periodLabel())
		return map[string]float64{}, nil
	}
	return metrics, err
}

type metricsRow = playdeveloperreporting.GooglePlayDeveloperReportingV1beta1MetricsRow

func rowValues(row *metricsRow) (map[string]float64, error) {
	values := make(map[string]float64)
	for _, metric := range row.Metrics {
		if metric == nil || metric.Metric == "" || metric.DecimalValue == nil {
			continue
		}
		value, err := strconv.ParseFloat(metric.DecimalValue.Value, 64)
		if err != nil {
			return nil, fmt.Errorf("failed to parse metric %q value %q: %w", metric.Metric, metric.DecimalValue.Value, err)
		}
		values[metric.Metric] = value
	}
	return values, nil
}

func rowDay(row *metricsRow) int64 {
	if row.StartTime == nil {
		return 0
	}
	return row.StartTime.Year*10000 + row.StartTime.Month*100 + row.StartTime.Day
}

func summarizeRows(rows []*metricsRow) (map[string]float64, error) {
	type parsedRow struct {
		day    int64
		values map[string]float64
	}

	parsed := make([]parsedRow, 0, len(rows))
	var latestDay int64
	for _, row := range rows {
		if row == nil {
			continue
		}
		values, err := rowValues(row)
		if err != nil {
			return nil, err
		}
		if len(values) == 0 {
			continue
		}
		day := rowDay(row)
		if day > latestDay {
			latestDay = day
		}
		parsed = append(parsed, parsedRow{day: day, values: values})
	}
	if len(parsed) == 0 {
		return nil, fmt.Errorf("%w for %s", errNoData, periodLabel())
	}

	type accumulator struct {
		weighted, weight, plain float64
		count                   int
	}
	totals := make(map[string]*accumulator)
	usersPerDay := make(map[int64]float64)

	for _, row := range parsed {
		users := row.values[distinctUsersMetric]
		if users > usersPerDay[row.day] {
			usersPerDay[row.day] = users
		} else if _, seen := usersPerDay[row.day]; !seen {
			usersPerDay[row.day] = users
		}

		for name, value := range row.values {
			if name == distinctUsersMetric {
				continue
			}
			if strings.HasSuffix(name, "UserWeighted") && row.day != latestDay {
				continue
			}
			acc := totals[name]
			if acc == nil {
				acc = &accumulator{}
				totals[name] = acc
			}
			acc.weighted += value * users
			acc.weight += users
			acc.plain += value
			acc.count++
		}
	}

	result := make(map[string]float64, len(totals)+1)
	for name, acc := range totals {
		if acc.weight > 0 {
			result[name] = acc.weighted / acc.weight
		} else {
			result[name] = acc.plain / float64(acc.count)
		}
	}

	var userSum float64
	for _, users := range usersPerDay {
		userSum += users
	}
	result[distinctUsersMetric] = math.Round(userSum / float64(len(usersPerDay)))

	return result, nil
}

func summarizeErrorCounts(rows []*metricsRow) (ErrorInfo, error) {
	info := ErrorInfo{Period: periodLabel(), ByType: make(map[string]float64)}
	for _, row := range rows {
		if row == nil {
			continue
		}
		values, err := rowValues(row)
		if err != nil {
			return ErrorInfo{}, err
		}
		count := values["errorReportCount"]
		info.ErrorReportCount += count
		if users := values[distinctUsersMetric]; users > info.DistinctUsers {
			info.DistinctUsers = users
		}
		for _, dimension := range row.Dimensions {
			if dimension != nil && dimension.Dimension == "reportType" && dimension.StringValue != "" {
				info.ByType[dimension.StringValue] += count
			}
		}
	}
	if len(rows) == 0 {
		return ErrorInfo{}, fmt.Errorf("%w for %s", errNoData, periodLabel())
	}
	return info, nil
}

func periodLabel() string {
	return fmt.Sprintf("%d days", days)
}
