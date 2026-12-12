package output

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintMarkdownSliceOfStructs(t *testing.T) {
	var buf bytes.Buffer
	previousWriter := writer
	SetWriter(&buf)
	t.Cleanup(func() {
		SetWriter(previousWriter)
	})

	Setup("markdown", false, false)

	type row struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}

	if err := Print([]row{{Name: "alpha", Value: "1"}, {Name: "beta", Value: "2"}}); err != nil {
		t.Fatalf("Print returned error: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "| NAME | VALUE |") {
		t.Fatalf("expected markdown header, got %q", out)
	}
	if !strings.Contains(out, "| alpha | 1 |") {
		t.Fatalf("expected first markdown row, got %q", out)
	}
}

func TestSetupSupportsMarkdownAlias(t *testing.T) {
	Setup("md", false, false)
	if currentFormat != FormatMarkdown {
		t.Fatalf("expected markdown format, got %q", currentFormat)
	}
}

func capture(t *testing.T, format string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previousWriter := writer
	SetWriter(&buf)
	t.Cleanup(func() { SetWriter(previousWriter) })
	Setup(format, false, false)
	return &buf
}

type apiLikeResponse struct {
	Track    string   `json:"track"`
	Releases []string `json:"releases,omitempty"`
	Hidden   int      `json:"-"`
	internal string
}

func TestPrintTableSkipsFieldsHiddenFromJSON(t *testing.T) {
	buf := capture(t, "table")

	err := Print(&apiLikeResponse{Track: "production", Releases: []string{"a", "b"}, Hidden: 200, internal: "x"})

	if err != nil {
		t.Fatalf("Print returned error: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "HIDDEN") || strings.Contains(out, "INTERNAL") {
		t.Fatalf("expected json:\"-\" and unexported fields to be skipped, got %q", out)
	}
	if !strings.Contains(out, `["a","b"]`) {
		t.Fatalf("expected nested value as JSON, got %q", out)
	}
}

func TestPrintTableRendersMapRecords(t *testing.T) {
	buf := capture(t, "table")

	err := Print(map[string]interface{}{"name": "default", "count": 2})

	if err != nil {
		t.Fatalf("Print returned error: %v", err)
	}
	out := buf.String()
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatalf("expected a table, got JSON fallback %q", out)
	}
	if !strings.Contains(out, "COUNT:") || !strings.Contains(out, "NAME:") {
		t.Fatalf("expected map keys as fields, got %q", out)
	}
}

func TestPrintCSVWritesSingleRecordAsOneRow(t *testing.T) {
	buf := capture(t, "csv")

	err := Print(apiLikeResponse{Track: "beta, open"})

	if err != nil {
		t.Fatalf("Print returned error: %v", err)
	}
	if want := "TRACK,RELEASES\n\"beta, open\",\n"; buf.String() != want {
		t.Fatalf("csv = %q, want %q", buf.String(), want)
	}
}

func TestPrintTSVKeepsMultilineValuesOnOneRow(t *testing.T) {
	buf := capture(t, "tsv")

	err := Print([]apiLikeResponse{{Track: "line one\nline\ttwo"}})

	if err != nil {
		t.Fatalf("Print returned error: %v", err)
	}
	if want := "TRACK\tRELEASES\nline one line two\t\n"; buf.String() != want {
		t.Fatalf("tsv = %q, want %q", buf.String(), want)
	}
}

func TestPrintMinimalReadsFirstFieldThroughPointer(t *testing.T) {
	buf := capture(t, "minimal")

	err := Print(&apiLikeResponse{Track: "internal"})

	if err != nil {
		t.Fatalf("Print returned error: %v", err)
	}
	if got := strings.TrimSpace(buf.String()); got != "internal" {
		t.Fatalf("minimal = %q, want %q", got, "internal")
	}
}

func TestPrintYAMLUsesJSONFieldNames(t *testing.T) {
	buf := capture(t, "yaml")
	type listing struct {
		ShortDescription string `json:"short_description"`
		VersionCode      int64  `json:"version_code"`
		Hidden           string `json:"-"`
	}

	err := Print(listing{ShortDescription: "hi", VersionCode: 1765500000000, Hidden: "x"})

	if err != nil {
		t.Fatalf("Print returned error: %v", err)
	}
	if want := "short_description: hi\nversion_code: 1765500000000\n"; buf.String() != want {
		t.Fatalf("yaml = %q, want %q", buf.String(), want)
	}
}

func TestIsValidFormatRejectsUnknownNames(t *testing.T) {
	for _, format := range []string{"json", "TABLE", "md", " yaml "} {
		if !IsValidFormat(format) {
			t.Fatalf("expected %q to be valid", format)
		}
	}
	for _, format := range []string{"tabel", "", "xml"} {
		if IsValidFormat(format) {
			t.Fatalf("expected %q to be invalid", format)
		}
	}
}
