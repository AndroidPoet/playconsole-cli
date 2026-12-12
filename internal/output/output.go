package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"text/tabwriter"

	"gopkg.in/yaml.v3"
)

// Format represents the output format
type Format string

const (
	FormatJSON     Format = "json"
	FormatTable    Format = "table"
	FormatMinimal  Format = "minimal"
	FormatTSV      Format = "tsv"
	FormatCSV      Format = "csv"
	FormatYAML     Format = "yaml"
	FormatMarkdown Format = "markdown"
)

var (
	currentFormat Format
	prettyPrint   bool
	quietMode     bool
	writer        io.Writer = os.Stdout
)

// Setup initializes the output formatter
func Setup(format string, pretty, quiet bool) {
	currentFormat = normalizeFormat(format)
	prettyPrint = pretty
	quietMode = quiet
}

// SetWriter sets the output writer (for testing)
func SetWriter(w io.Writer) {
	writer = w
}

// Print outputs data in the configured format
func Print(data interface{}) error {
	switch currentFormat {
	case FormatJSON:
		return printJSON(data)
	case FormatTable:
		return printTable(data)
	case FormatMinimal:
		return printMinimal(data)
	case FormatTSV:
		return printTSV(data)
	case FormatCSV:
		return printCSV(data)
	case FormatYAML:
		return printYAML(data)
	case FormatMarkdown:
		return printMarkdown(data)
	default:
		return printJSON(data)
	}
}

// Human-readable status messages go to stderr so that stdout only ever
// carries the machine-readable payload printed by Print. This keeps
// `gpc ... | jq` working even when a command logs progress.

// PrintSuccess prints a success message (respects quiet mode)
func PrintSuccess(format string, args ...interface{}) {
	if !quietMode {
		_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
}

// PrintInfo prints an info message (respects quiet mode)
func PrintInfo(format string, args ...interface{}) {
	if !quietMode {
		_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
}

// PrintError prints an error message (always shown)
func PrintError(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "Error: "+format+"\n", args...)
}

// PrintWarning prints a warning message
func PrintWarning(format string, args ...interface{}) {
	if !quietMode {
		fmt.Fprintf(os.Stderr, "Warning: "+format+"\n", args...)
	}
}

func printJSON(data interface{}) error {
	var output []byte
	var err error

	if prettyPrint {
		output, err = json.MarshalIndent(data, "", "  ")
	} else {
		output, err = json.Marshal(data)
	}

	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	if _, err := fmt.Fprintln(writer, string(output)); err != nil {
		return fmt.Errorf("failed to write JSON output: %w", err)
	}
	return nil
}

func tabulate(data interface{}) (headers []string, rows [][]string, single, ok bool) {
	v := indirect(reflect.ValueOf(data))
	if !v.IsValid() {
		return nil, nil, false, false
	}

	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		elems := make([]reflect.Value, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			elems = append(elems, indirect(v.Index(i)))
		}
		if len(elems) == 0 {
			return nil, [][]string{}, false, true
		}

		first := elems[0]
		if !first.IsValid() {
			return nil, nil, false, false
		}
		switch first.Kind() {
		case reflect.Struct:
			fields := structFields(first.Type())
			for _, elem := range elems {
				rows = append(rows, structCells(elem, fields))
			}
			return fieldHeaders(fields), rows, false, true
		case reflect.Map:
			keys := unionMapKeys(elems)
			for _, elem := range elems {
				rows = append(rows, mapCells(elem, keys))
			}
			return upper(keys), rows, false, true
		default:
			for _, elem := range elems {
				rows = append(rows, []string{cell(elem)})
			}
			return []string{"VALUE"}, rows, false, true
		}
	case reflect.Struct:
		fields := structFields(v.Type())
		return fieldHeaders(fields), [][]string{structCells(v, fields)}, true, true
	case reflect.Map:
		keys := unionMapKeys([]reflect.Value{v})
		return upper(keys), [][]string{mapCells(v, keys)}, true, true
	default:
		return nil, nil, false, false
	}
}

func indirect(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

type structField struct {
	index  int
	header string
}

func structFields(t reflect.Type) []structField {
	fields := make([]structField, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name := field.Name
		if tag := field.Tag.Get("json"); tag != "" {
			tagName := strings.Split(tag, ",")[0]
			if tagName == "-" {
				continue
			}
			if tagName != "" {
				name = tagName
			}
		}
		fields = append(fields, structField{index: i, header: strings.ToUpper(name)})
	}
	return fields
}

func fieldHeaders(fields []structField) []string {
	headers := make([]string, 0, len(fields))
	for _, f := range fields {
		headers = append(headers, f.header)
	}
	return headers
}

func structCells(v reflect.Value, fields []structField) []string {
	cells := make([]string, 0, len(fields))
	for _, f := range fields {
		cells = append(cells, cell(v.Field(f.index)))
	}
	return cells
}

func unionMapKeys(maps []reflect.Value) []string {
	seen := make(map[string]bool)
	keys := make([]string, 0)
	for _, m := range maps {
		if !m.IsValid() || m.Kind() != reflect.Map {
			continue
		}
		for _, key := range m.MapKeys() {
			name := fmt.Sprintf("%v", key.Interface())
			if !seen[name] {
				seen[name] = true
				keys = append(keys, name)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

func mapCells(m reflect.Value, keys []string) []string {
	cells := make([]string, len(keys))
	if !m.IsValid() || m.Kind() != reflect.Map {
		return cells
	}
	byName := make(map[string]reflect.Value, m.Len())
	for _, key := range m.MapKeys() {
		byName[fmt.Sprintf("%v", key.Interface())] = m.MapIndex(key)
	}
	for i, key := range keys {
		if value, found := byName[key]; found {
			cells[i] = cell(value)
		}
	}
	return cells
}

func upper(values []string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = strings.ToUpper(value)
	}
	return out
}

func cell(v reflect.Value) string {
	v = indirect(v)
	if !v.IsValid() {
		return ""
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprintf("%v", v.Interface())
	}
	if (v.Kind() == reflect.Slice || v.Kind() == reflect.Map) && v.IsNil() {
		return ""
	}
	encoded, err := json.Marshal(v.Interface())
	if err != nil {
		return fmt.Sprintf("%v", v.Interface())
	}
	return string(encoded)
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

func singleLine(values []string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = lineBreaks.Replace(value)
	}
	return out
}

func printTable(data interface{}) error {
	headers, rows, single, ok := tabulate(data)
	if !ok {
		return printJSON(data)
	}
	if len(rows) == 0 {
		if _, err := fmt.Fprintln(writer, "(no results)"); err != nil {
			return fmt.Errorf("failed to write table output: %w", err)
		}
		return nil
	}

	w := tabwriter.NewWriter(writer, 0, 0, 2, ' ', 0)
	if single {
		values := singleLine(rows[0])
		for i, header := range headers {
			if _, err := fmt.Fprintf(w, "%s:\t%s\n", header, values[i]); err != nil {
				return fmt.Errorf("failed to write table field: %w", err)
			}
		}
	} else {
		if _, err := fmt.Fprintln(w, strings.Join(headers, "\t")); err != nil {
			return fmt.Errorf("failed to write table header: %w", err)
		}
		if _, err := fmt.Fprintln(w, strings.Repeat("-\t", len(headers))); err != nil {
			return fmt.Errorf("failed to write table separator: %w", err)
		}
		for _, row := range rows {
			if _, err := fmt.Fprintln(w, strings.Join(singleLine(row), "\t")); err != nil {
				return fmt.Errorf("failed to write table row: %w", err)
			}
		}
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("failed to write table output: %w", err)
	}
	return nil
}

func printMinimal(data interface{}) error {
	_, rows, _, ok := tabulate(data)
	if !ok {
		if _, err := fmt.Fprintln(writer, data); err != nil {
			return fmt.Errorf("failed to write minimal output: %w", err)
		}
		return nil
	}
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		if _, err := fmt.Fprintln(writer, row[0]); err != nil {
			return fmt.Errorf("failed to write minimal output: %w", err)
		}
	}
	return nil
}

func printTSV(data interface{}) error {
	headers, rows, _, ok := tabulate(data)
	if !ok {
		return printJSON(data)
	}
	if len(rows) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(writer, strings.Join(headers, "\t")); err != nil {
		return fmt.Errorf("failed to write TSV header: %w", err)
	}
	for _, row := range rows {
		if _, err := fmt.Fprintln(writer, strings.Join(singleLine(row), "\t")); err != nil {
			return fmt.Errorf("failed to write TSV row: %w", err)
		}
	}
	return nil
}

func printCSV(data interface{}) error {
	headers, rows, _, ok := tabulate(data)
	if !ok {
		return printJSON(data)
	}
	if len(rows) == 0 {
		return nil
	}

	w := csv.NewWriter(writer)
	if err := w.Write(headers); err != nil {
		return fmt.Errorf("failed to write CSV header: %w", err)
	}
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			return fmt.Errorf("failed to write CSV row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return fmt.Errorf("failed to write CSV output: %w", err)
	}
	return nil
}

func printYAML(data interface{}) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var generic interface{}
	if err := decoder.Decode(&generic); err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}

	out, err := yaml.Marshal(plainNumbers(generic))
	if err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}
	if _, err := fmt.Fprint(writer, string(out)); err != nil {
		return fmt.Errorf("failed to write YAML output: %w", err)
	}
	return nil
}

func plainNumbers(value interface{}) interface{} {
	switch typed := value.(type) {
	case json.Number:
		if i, err := typed.Int64(); err == nil {
			return i
		}
		if f, err := typed.Float64(); err == nil {
			return f
		}
		return typed.String()
	case map[string]interface{}:
		for key, item := range typed {
			typed[key] = plainNumbers(item)
		}
		return typed
	case []interface{}:
		for i, item := range typed {
			typed[i] = plainNumbers(item)
		}
		return typed
	default:
		return value
	}
}

func printMarkdown(data interface{}) error {
	headers, rows, single, ok := tabulate(data)
	if !ok {
		return printJSON(data)
	}

	if single {
		fields := headers
		headers = []string{"FIELD", "VALUE"}
		record := rows[0]
		rows = make([][]string, 0, len(fields))
		for i, field := range fields {
			rows = append(rows, []string{field, record[i]})
		}
	} else if len(rows) == 0 {
		headers = []string{"Result"}
	}

	lines := make([][]string, 0, len(rows)+2)
	lines = append(lines, escapeMarkdownRow(headers))
	separator := make([]string, len(headers))
	for i := range separator {
		separator[i] = "---"
	}
	lines = append(lines, separator)
	for _, row := range rows {
		lines = append(lines, escapeMarkdownRow(singleLine(row)))
	}

	for _, line := range lines {
		if _, err := fmt.Fprintf(writer, "| %s |\n", strings.Join(line, " | ")); err != nil {
			return fmt.Errorf("failed to write markdown output: %w", err)
		}
	}
	return nil
}

func escapeMarkdownRow(values []string) []string {
	escaped := make([]string, len(values))
	for i, value := range values {
		escaped[i] = strings.ReplaceAll(value, "|", "\\|")
	}
	return escaped
}

const FormatNames = "json, table, minimal, tsv, csv, yaml, markdown (md)"

func IsValidFormat(format string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "md", string(FormatJSON), string(FormatTable), string(FormatMinimal), string(FormatTSV),
		string(FormatCSV), string(FormatYAML), string(FormatMarkdown):
		return true
	}
	return false
}

func normalizeFormat(format string) Format {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "md", "markdown":
		return FormatMarkdown
	case string(FormatTable):
		return FormatTable
	case string(FormatMinimal):
		return FormatMinimal
	case string(FormatTSV):
		return FormatTSV
	case string(FormatCSV):
		return FormatCSV
	case string(FormatYAML):
		return FormatYAML
	default:
		return FormatJSON
	}
}

// Result wraps a successful operation result
type Result struct {
	Success bool        `json:"success"`
	Message string      `json:"message,omitempty"`
	Data    interface{} `json:"data,omitempty"`
}

// NewResult creates a new result
func NewResult(success bool, message string, data interface{}) *Result {
	return &Result{
		Success: success,
		Message: message,
		Data:    data,
	}
}

// PrintResult prints an operation result
func PrintResult(success bool, message string, data interface{}) error {
	return Print(NewResult(success, message, data))
}
