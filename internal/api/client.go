package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
	"google.golang.org/api/androidpublisher/v3"
	"google.golang.org/api/option"

	"github.com/AndroidPoet/playconsole-cli/internal/cli"
	"github.com/AndroidPoet/playconsole-cli/internal/config"
	"github.com/AndroidPoet/playconsole-cli/internal/output"
)

// Client wraps the Android Publisher API client
type Client struct {
	service     *androidpublisher.Service
	packageName string
	timeout     time.Duration
	debug       bool
}

// debugTransport wraps http.RoundTripper to log requests
type debugTransport struct {
	base http.RoundTripper
}

func (t *debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Debug output goes to stderr so it never corrupts machine-readable stdout.
	fmt.Fprintf(os.Stderr, "DEBUG: %s %s\n", req.Method, redactURL(req.URL))
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "DEBUG: request failed: %v\n", err)
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "DEBUG: response %s\n", resp.Status)
	return resp, nil
}

func redactURL(u *url.URL) string {
	redacted := *u

	segments := strings.Split(redacted.EscapedPath(), "/")
	for i := 1; i < len(segments); i++ {
		if segments[i-1] != "tokens" {
			continue
		}
		token, action, hasAction := strings.Cut(segments[i], ":")
		if token == "" {
			continue
		}
		segments[i] = "REDACTED"
		if hasAction {
			segments[i] += ":" + action
		}
	}
	redacted.Path = strings.Join(segments, "/")
	redacted.RawPath = ""

	query := redacted.Query()
	if query.Has("token") {
		query.Set("token", "REDACTED")
		redacted.RawQuery = query.Encode()
	}

	return redacted.String()
}

// NewClient creates a new API client
func NewClient(packageName string, timeout time.Duration) (*Client, error) {
	ctx := context.Background()
	timeout = cli.ResolveTimeout(timeout)

	// Get credentials
	creds, err := config.GetCredentials()
	if err != nil {
		return nil, err
	}

	// Create JWT config
	jwtConfig, err := google.JWTConfigFromJSON(creds, androidpublisher.AndroidpublisherScope)
	if err != nil {
		return nil, fmt.Errorf("failed to parse credentials: %w", err)
	}

	// Create HTTP client
	httpClient := jwtConfig.Client(ctx)

	// Add debug transport if enabled
	if config.IsDebug() {
		httpClient.Transport = &debugTransport{base: httpClient.Transport}
	}

	// Create service
	service, err := androidpublisher.NewService(ctx, option.WithHTTPClient(httpClient))
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}

	return &Client{
		service:     service,
		packageName: packageName,
		timeout:     timeout,
		debug:       config.IsDebug(),
	}, nil
}

// GetService returns the underlying Android Publisher service
func (c *Client) GetService() *androidpublisher.Service {
	return c.service
}

// GetPackageName returns the package name
func (c *Client) GetPackageName() string {
	return c.packageName
}

// Context returns a context with timeout
func (c *Client) Context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), c.timeout)
}

// Apps returns the applications service
func (c *Client) Apps() *androidpublisher.ApplicationsService {
	return c.service.Applications
}

// Edits returns the edits service
func (c *Client) Edits() *androidpublisher.EditsService {
	return c.service.Edits
}

// InAppProducts returns the in-app products service
func (c *Client) InAppProducts() *androidpublisher.InappproductsService {
	return c.service.Inappproducts
}

// Reviews returns the reviews service
func (c *Client) Reviews() *androidpublisher.ReviewsService {
	return c.service.Reviews
}

// Purchases returns the purchases service
func (c *Client) Purchases() *androidpublisher.PurchasesService {
	return c.service.Purchases
}

// Monetization returns the monetization service
func (c *Client) Monetization() *androidpublisher.MonetizationService {
	return c.service.Monetization
}

// Users returns the users service
func (c *Client) Users() *androidpublisher.UsersService {
	return c.service.Users
}

// Grants returns the grants service
func (c *Client) Grants() *androidpublisher.GrantsService {
	return c.service.Grants
}

// Orders returns the orders service
func (c *Client) Orders() *androidpublisher.OrdersService {
	return c.service.Orders
}

// ExternalTransactions returns the external transactions service
func (c *Client) ExternalTransactions() *androidpublisher.ExternaltransactionsService {
	return c.service.Externaltransactions
}

// AppRecovery returns the app recovery service
func (c *Client) AppRecovery() *androidpublisher.ApprecoveryService {
	return c.service.Apprecovery
}

// GeneratedAPKs returns the generated APKs service
func (c *Client) GeneratedAPKs() *androidpublisher.GeneratedapksService {
	return c.service.Generatedapks
}

// SystemAPKs returns the system APKs service
func (c *Client) SystemAPKs() *androidpublisher.SystemapksService {
	return c.service.Systemapks
}

// Edit represents an active edit session.
//
// Lifecycle: an edit created with CreateEdit is discarded on Close unless it
// was committed or Keep was called. An edit obtained with GetEdit belongs to
// the caller and is never discarded implicitly.
type Edit struct {
	client    *Client
	editID    string
	ctx       context.Context
	cancel    context.CancelFunc
	committed bool
	keep      bool
	staged    bool
}

func (c *Client) OpenEdit() (*Edit, error) {
	id := cli.GetEditID()
	if id == "" {
		return c.CreateEdit()
	}

	edit, err := c.GetEdit(id)
	if err != nil {
		return nil, err
	}
	edit.staged = true
	return edit, nil
}

// CreateEdit creates a new edit session
func (c *Client) CreateEdit() (*Edit, error) {
	ctx, cancel := c.Context()

	edit, err := c.service.Edits.Insert(c.packageName, nil).Context(ctx).Do()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create edit: %w", err)
	}

	return &Edit{
		client: c,
		editID: edit.Id,
		ctx:    ctx,
		cancel: cancel,
	}, nil
}

// GetEdit returns an existing edit by ID
func (c *Client) GetEdit(editID string) (*Edit, error) {
	ctx, cancel := c.Context()

	edit, err := c.service.Edits.Get(c.packageName, editID).Context(ctx).Do()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to get edit: %w", err)
	}

	return &Edit{
		client: c,
		editID: edit.Id,
		ctx:    ctx,
		cancel: cancel,
		keep:   true,
	}, nil
}

// ID returns the edit ID
func (e *Edit) ID() string {
	return e.editID
}

// Context returns the edit context
func (e *Edit) Context() context.Context {
	return e.ctx
}

// Validate validates the edit
func (e *Edit) Validate() error {
	_, err := e.client.service.Edits.Validate(e.client.packageName, e.editID).Context(e.ctx).Do()
	if err != nil {
		return fmt.Errorf("edit validation failed: %w", err)
	}
	return nil
}

func (e *Edit) IsStaged() bool {
	return e.staged
}

// Commit commits the edit
func (e *Edit) Commit() error {
	if e.staged {
		output.PrintInfo("Changes staged in edit %s (not committed); run 'gpc edits commit --edit-id %s' to apply them", e.editID, e.editID)
		return nil
	}

	call := e.client.service.Edits.Commit(e.client.packageName, e.editID).Context(e.ctx)
	if cli.ChangesNotSentForReview() {
		call = call.ChangesNotSentForReview(true)
	}
	if _, err := call.Do(); err != nil {
		if strings.Contains(err.Error(), "changesNotSentForReview") && !cli.ChangesNotSentForReview() {
			return fmt.Errorf("failed to commit edit (retry with --changes-not-sent-for-review, then send the changes for review in Play Console): %w", err)
		}
		return fmt.Errorf("failed to commit edit: %w", err)
	}
	e.committed = true
	return nil
}

// Delete deletes the edit without committing
func (e *Edit) Delete() error {
	err := e.client.service.Edits.Delete(e.client.packageName, e.editID).Context(e.ctx).Do()
	if err != nil {
		return fmt.Errorf("failed to delete edit: %w", err)
	}
	e.keep = true // nothing left to discard
	return nil
}

// Keep marks the edit as intentionally left open on the server, so Close
// will not discard it (used by --commit=false flows).
func (e *Edit) Keep() {
	e.keep = true
}

// Close releases resources. An uncommitted edit that was not explicitly kept
// is deleted so that failed or read-only commands do not leave stale edits
// behind. Deletion uses a fresh short context because the edit context may
// already be expired or cancelled.
func (e *Edit) Close() {
	if !e.committed && !e.keep {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_ = e.client.service.Edits.Delete(e.client.packageName, e.editID).Context(ctx).Do()
		cancel()
		e.keep = true
	}
	e.cancel()
}

// Tracks returns the tracks service for this edit
func (e *Edit) Tracks() *androidpublisher.EditsTracksService {
	return e.client.service.Edits.Tracks
}

// Bundles returns the bundles service for this edit
func (e *Edit) Bundles() *androidpublisher.EditsBundlesService {
	return e.client.service.Edits.Bundles
}

// APKs returns the APKs service for this edit
func (e *Edit) APKs() *androidpublisher.EditsApksService {
	return e.client.service.Edits.Apks
}

// Listings returns the listings service for this edit
func (e *Edit) Listings() *androidpublisher.EditsListingsService {
	return e.client.service.Edits.Listings
}

// Images returns the images service for this edit
func (e *Edit) Images() *androidpublisher.EditsImagesService {
	return e.client.service.Edits.Images
}

// Details returns the details service for this edit
func (e *Edit) Details() *androidpublisher.EditsDetailsService {
	return e.client.service.Edits.Details
}

// Testers returns the testers service for this edit
func (e *Edit) Testers() *androidpublisher.EditsTestersService {
	return e.client.service.Edits.Testers
}

// DeobfuscationFiles returns the deobfuscation files service for this edit
func (e *Edit) DeobfuscationFiles() *androidpublisher.EditsDeobfuscationfilesService {
	return e.client.service.Edits.Deobfuscationfiles
}

// ExpansionFiles returns the expansion files service for this edit
func (e *Edit) ExpansionFiles() *androidpublisher.EditsExpansionfilesService {
	return e.client.service.Edits.Expansionfiles
}
