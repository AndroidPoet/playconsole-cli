package diff

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"google.golang.org/api/androidpublisher/v3"

	"github.com/AndroidPoet/playconsole-cli/internal/api"
	"github.com/AndroidPoet/playconsole-cli/internal/cli"
	"github.com/AndroidPoet/playconsole-cli/internal/config"
	"github.com/AndroidPoet/playconsole-cli/internal/output"
)

// DiffCmd compares edit state vs live version
var DiffCmd = &cobra.Command{
	Use:   "diff",
	Short: "Show differences between draft edit and live app",
	Long: `Compare a draft edit against the live version of the app.

Play allows one open edit per app, so the live state cannot be read while
a draft is open. 'gpc edits create' therefore saves the live state next to
the config file, and diff compares the draft against that baseline. The
draft edit given with --edit-id is left untouched. Listings are keyed by
language and tracks by track name.`,
	RunE: runDiff,
}

var (
	editID  string
	section string
)

func init() {
	DiffCmd.Flags().StringVar(&editID, "edit-id", "", "edit ID from 'gpc edits create' to compare against live")
	cli.MustMarkFlagRequired(DiffCmd, "edit-id")
	DiffCmd.Flags().StringVar(&section, "section", "all", "section to diff: listings, tracks, all")
}

// DiffResult represents the diff of one section
type DiffResult struct {
	Section   string   `json:"section"`
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Changed   []string `json:"changed"`
	Unchanged int      `json:"unchanged"`
	Error     string   `json:"error,omitempty"`
}

func newDiffResult(section string) DiffResult {
	return DiffResult{
		Section: section,
		Added:   []string{},
		Removed: []string{},
		Changed: []string{},
	}
}

// compare fills result from two keyed maps: keys only in draft are added,
// keys only in base are removed, and shared keys are changed or unchanged
// according to equal.
func compare[T any](result *DiffResult, base, draft map[string]T, equal func(a, b T) bool) {
	for key, d := range draft {
		b, ok := base[key]
		switch {
		case !ok:
			result.Added = append(result.Added, key)
		case equal(b, d):
			result.Unchanged++
		default:
			result.Changed = append(result.Changed, key)
		}
	}
	for key := range base {
		if _, ok := draft[key]; !ok {
			result.Removed = append(result.Removed, key)
		}
	}
	sort.Strings(result.Added)
	sort.Strings(result.Removed)
	sort.Strings(result.Changed)
}

func fetchListings(client *api.Client, edit *api.Edit) (map[string]*androidpublisher.Listing, error) {
	resp, err := edit.Listings().List(client.GetPackageName(), edit.ID()).Context(edit.Context()).Do()
	if err != nil {
		return nil, err
	}
	listings := make(map[string]*androidpublisher.Listing, len(resp.Listings))
	for _, l := range resp.Listings {
		listings[l.Language] = l
	}
	return listings, nil
}

func listingsEqual(a, b *androidpublisher.Listing) bool {
	return a.Title == b.Title &&
		a.ShortDescription == b.ShortDescription &&
		a.FullDescription == b.FullDescription &&
		a.Video == b.Video
}

func fetchTracks(client *api.Client, edit *api.Edit) (map[string]*androidpublisher.Track, error) {
	resp, err := edit.Tracks().List(client.GetPackageName(), edit.ID()).Context(edit.Context()).Do()
	if err != nil {
		return nil, err
	}
	tracks := make(map[string]*androidpublisher.Track, len(resp.Tracks))
	for _, t := range resp.Tracks {
		tracks[t.Track] = t
	}
	return tracks, nil
}

// releaseSignature summarises a track's releases independent of order
func releaseSignature(t *androidpublisher.Track) string {
	sigs := make([]string, 0, len(t.Releases))
	for _, r := range t.Releases {
		sigs = append(sigs, fmt.Sprintf("%s|%s|%g|%v", r.Name, r.Status, r.UserFraction, []int64(r.VersionCodes)))
	}
	sort.Strings(sigs)
	return strings.Join(sigs, "\n")
}

func tracksEqual(a, b *androidpublisher.Track) bool {
	return releaseSignature(a) == releaseSignature(b)
}

type Baseline struct {
	Listings map[string]*androidpublisher.Listing `json:"listings"`
	Tracks   map[string]*androidpublisher.Track   `json:"tracks"`
}

func baselinePath(packageName, id string) string {
	dir := filepath.Join(filepath.Dir(config.GetConfigPath()), "edit-baselines")
	return filepath.Join(dir, fmt.Sprintf("%s-%s.json", packageName, id))
}

func SaveBaseline(client *api.Client, edit *api.Edit) error {
	listings, err := fetchListings(client, edit)
	if err != nil {
		return err
	}
	tracks, err := fetchTracks(client, edit)
	if err != nil {
		return err
	}

	data, err := json.Marshal(Baseline{Listings: listings, Tracks: tracks})
	if err != nil {
		return err
	}
	path := baselinePath(client.GetPackageName(), edit.ID())
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func RemoveBaseline(packageName, id string) {
	_ = os.Remove(baselinePath(packageName, id))
}

func loadBaseline(packageName, id string) (*Baseline, error) {
	data, err := os.ReadFile(baselinePath(packageName, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no live baseline saved for edit %s: diff works for edits opened with 'gpc edits create' on this machine", id)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read baseline: %w", err)
	}

	baseline := &Baseline{}
	if err := json.Unmarshal(data, baseline); err != nil {
		return nil, fmt.Errorf("failed to parse baseline: %w", err)
	}
	return baseline, nil
}

func diffListings(client *api.Client, baseline *Baseline, draft *api.Edit) DiffResult {
	result := newDiffResult("listings")

	current, err := fetchListings(client, draft)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	compare(&result, baseline.Listings, current, listingsEqual)
	return result
}

func diffTracks(client *api.Client, baseline *Baseline, draft *api.Edit) DiffResult {
	result := newDiffResult("tracks")

	current, err := fetchTracks(client, draft)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	compare(&result, baseline.Tracks, current, tracksEqual)
	return result
}

func runDiff(cmd *cobra.Command, args []string) error {
	if err := cli.RequirePackage(cmd); err != nil {
		return err
	}

	switch section {
	case "all", "listings", "tracks":
	default:
		return fmt.Errorf("invalid section '%s': use listings, tracks or all", section)
	}

	baseline, err := loadBaseline(cli.GetPackageName(), editID)
	if err != nil {
		return err
	}

	client, err := api.NewClient(cli.GetPackageName(), 60*time.Second)
	if err != nil {
		return err
	}

	draft, err := client.GetEdit(editID)
	if err != nil {
		return err
	}
	defer draft.Close()

	results := make([]DiffResult, 0, 2)

	if section == "all" || section == "listings" {
		results = append(results, diffListings(client, baseline, draft))
	}

	if section == "all" || section == "tracks" {
		results = append(results, diffTracks(client, baseline, draft))
	}

	return output.Print(results)
}
