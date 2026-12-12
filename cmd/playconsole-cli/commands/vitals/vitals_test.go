package vitals

import (
	"errors"
	"testing"
	"time"

	playdeveloperreporting "google.golang.org/api/playdeveloperreporting/v1beta1"
)

func dailyRow(day int64, dimension string, metrics map[string]string) *metricsRow {
	row := &metricsRow{
		StartTime: &playdeveloperreporting.GoogleTypeDateTime{Year: 2026, Month: 12, Day: day},
	}
	if dimension != "" {
		row.Dimensions = []*playdeveloperreporting.GooglePlayDeveloperReportingV1beta1DimensionValue{
			{Dimension: "reportType", StringValue: dimension},
		}
	}
	for name, value := range metrics {
		row.Metrics = append(row.Metrics, &playdeveloperreporting.GooglePlayDeveloperReportingV1beta1MetricValue{
			Metric:       name,
			DecimalValue: &playdeveloperreporting.GoogleTypeDecimal{Value: value},
		})
	}
	return row
}

func TestSummarizeRowsWeightsRatesByDistinctUsers(t *testing.T) {
	rows := []*metricsRow{
		dailyRow(1, "", map[string]string{"crashRate": "0.10", "distinctUsers": "100"}),
		dailyRow(2, "", map[string]string{"crashRate": "0.02", "distinctUsers": "300"}),
	}

	got, err := summarizeRows(rows)

	if err != nil {
		t.Fatalf("summarizeRows returned error: %v", err)
	}
	if want := 0.04; !near(got["crashRate"], want) {
		t.Fatalf("crashRate = %v, want %v", got["crashRate"], want)
	}
	if want := 200.0; got[distinctUsersMetric] != want {
		t.Fatalf("distinctUsers = %v, want %v", got[distinctUsersMetric], want)
	}
}

func TestSummarizeRowsTakesRollingMetricsFromLatestDay(t *testing.T) {
	rows := []*metricsRow{
		dailyRow(2, "", map[string]string{"crashRate28dUserWeighted": "0.05", "distinctUsers": "10"}),
		dailyRow(1, "", map[string]string{"crashRate28dUserWeighted": "0.50", "distinctUsers": "1000"}),
	}

	got, err := summarizeRows(rows)

	if err != nil {
		t.Fatalf("summarizeRows returned error: %v", err)
	}
	if want := 0.05; !near(got["crashRate28dUserWeighted"], want) {
		t.Fatalf("crashRate28dUserWeighted = %v, want %v", got["crashRate28dUserWeighted"], want)
	}
}

func TestSummarizeRowsAveragesPlainlyWhenNoUsersReported(t *testing.T) {
	rows := []*metricsRow{
		dailyRow(1, "", map[string]string{"anrRate": "0.2"}),
		dailyRow(2, "", map[string]string{"anrRate": "0.4"}),
	}

	got, err := summarizeRows(rows)

	if err != nil {
		t.Fatalf("summarizeRows returned error: %v", err)
	}
	if want := 0.3; !near(got["anrRate"], want) {
		t.Fatalf("anrRate = %v, want %v", got["anrRate"], want)
	}
}

func TestSummarizeRowsReturnsNoDataForEmptyResponse(t *testing.T) {
	_, err := summarizeRows(nil)

	if !errors.Is(err, errNoData) {
		t.Fatalf("expected errNoData, got %v", err)
	}
}

func TestSummarizeRowsFailsOnMalformedDecimal(t *testing.T) {
	rows := []*metricsRow{dailyRow(1, "", map[string]string{"crashRate": "not-a-number"})}

	_, err := summarizeRows(rows)

	if err == nil || errors.Is(err, errNoData) {
		t.Fatalf("expected parse error, got %v", err)
	}
}

func TestSummarizeErrorCountsSumsByReportType(t *testing.T) {
	rows := []*metricsRow{
		dailyRow(1, "CRASH", map[string]string{"errorReportCount": "4", "distinctUsers": "3"}),
		dailyRow(2, "CRASH", map[string]string{"errorReportCount": "2", "distinctUsers": "1"}),
		dailyRow(2, "ANR", map[string]string{"errorReportCount": "1", "distinctUsers": "1"}),
	}

	got, err := summarizeErrorCounts(rows)

	if err != nil {
		t.Fatalf("summarizeErrorCounts returned error: %v", err)
	}
	if got.ErrorReportCount != 7 || got.ByType["CRASH"] != 6 || got.ByType["ANR"] != 1 {
		t.Fatalf("unexpected counts: %+v", got)
	}
	if got.DistinctUsers != 3 {
		t.Fatalf("DistinctUsers = %v, want 3", got.DistinctUsers)
	}
}

func TestTimelineSpecClampsEndToDailyFreshness(t *testing.T) {
	previousDays := days
	days = 7
	t.Cleanup(func() { days = previousDays })
	loc, err := time.LoadLocation(reportingTimeZone)
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	stale := time.Now().In(loc).AddDate(0, 0, -3)
	freshness := &freshnessInfo{
		Freshnesses: []*playdeveloperreporting.GooglePlayDeveloperReportingV1beta1FreshnessInfoFreshness{
			{AggregationPeriod: "HOURLY", LatestEndTime: &playdeveloperreporting.GoogleTypeDateTime{Year: 2000, Month: 1, Day: 1}},
			{AggregationPeriod: dailyAggregation, LatestEndTime: &playdeveloperreporting.GoogleTypeDateTime{
				Year: int64(stale.Year()), Month: int64(stale.Month()), Day: int64(stale.Day()),
			}},
		},
	}

	spec, err := timelineSpec(freshness)

	if err != nil {
		t.Fatalf("timelineSpec returned error: %v", err)
	}
	if spec.AggregationPeriod != dailyAggregation {
		t.Fatalf("AggregationPeriod = %q, want %q", spec.AggregationPeriod, dailyAggregation)
	}
	if spec.EndTime.Year != int64(stale.Year()) || spec.EndTime.Month != int64(stale.Month()) || spec.EndTime.Day != int64(stale.Day()) {
		t.Fatalf("end = %+v, want freshness day %s", spec.EndTime, stale.Format("2006-01-02"))
	}
	wantStart := stale.AddDate(0, 0, -7)
	if spec.StartTime.Day != int64(wantStart.Day()) || spec.StartTime.Month != int64(wantStart.Month()) {
		t.Fatalf("start = %+v, want %s", spec.StartTime, wantStart.Format("2006-01-02"))
	}
}

func TestTimelineSpecKeepsTodayWithoutFreshness(t *testing.T) {
	previousDays := days
	days = 1
	t.Cleanup(func() { days = previousDays })
	loc, err := time.LoadLocation(reportingTimeZone)
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}

	spec, err := timelineSpec(nil)

	if err != nil {
		t.Fatalf("timelineSpec returned error: %v", err)
	}
	if today := time.Now().In(loc); spec.EndTime.Day != int64(today.Day()) {
		t.Fatalf("end day = %d, want %d", spec.EndTime.Day, today.Day())
	}
}

func near(a, b float64) bool {
	diff := a - b
	return diff < 1e-9 && diff > -1e-9
}
