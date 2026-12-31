package sqlstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/overlay/content"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Overlay content and the bindings of overlay plans to content digests. Content is immutable public
// data; its bytes are checked against the digest when it is stored. A binding records the plan
// version and recipe reference it was made for, so a later catalog change is visible.

type overlayContentRow struct {
	bun.BaseModel `bun:"table:overlay_content"`

	SHA256       string    `bun:"sha256,pk"`
	MediaType    string    `bun:"media_type"`
	Size         int64     `bun:"size"`
	Data         []byte    `bun:"data"`
	Source       string    `bun:"source"`
	DeviceFolder string    `bun:"device_folder"`
	UploadedAt   time.Time `bun:"uploaded_at"`
	UploadedBy   int64     `bun:"uploaded_by"`
}

type overlayRow struct {
	bun.BaseModel `bun:"table:overlays"`

	PlanID             string    `bun:"plan_id,pk"`
	PlanVersion        int       `bun:"plan_version"`
	Adapter            string    `bun:"adapter"`
	RecipeModel        string    `bun:"recipe_model"`
	RecipeStockVersion uint32    `bun:"recipe_stock_version"`
	RecipeID           string    `bun:"recipe_id"`
	OutputSHA256       string    `bun:"output_sha256"`
	ContentSHA256      string    `bun:"content_sha256"`
	CreatedAt          time.Time `bun:"created_at"`
	CreatedBy          int64     `bun:"created_by"`
}

func validSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (r *overlayContentRow) content() store.OverlayContent {
	source := r.Source
	if source == "" {
		source = store.OverlaySourceUpload
	}
	return store.OverlayContent{SHA256: r.SHA256, MediaType: r.MediaType, Size: r.Size, Data: r.Data,
		Source: source, DeviceFolder: r.DeviceFolder, UploadedAt: r.UploadedAt.UTC(), UploadedBy: r.UploadedBy}
}

func (r *overlayRow) overlay() store.Overlay {
	return store.Overlay{PlanID: r.PlanID, PlanVersion: r.PlanVersion, Adapter: r.Adapter,
		RecipeModel: r.RecipeModel, RecipeStockVersion: r.RecipeStockVersion, RecipeID: r.RecipeID,
		OutputSHA256: r.OutputSHA256, ContentSHA256: r.ContentSHA256, CreatedAt: r.CreatedAt.UTC(), CreatedBy: r.CreatedBy}
}

func normalizeOverlayContent(c *store.OverlayContent) error {
	c.Source = strings.ToLower(strings.TrimSpace(c.Source))
	if c.Source == "" {
		c.Source = store.OverlaySourceUpload
	}
	c.DeviceFolder = strings.ToLower(strings.TrimSpace(c.DeviceFolder))
	switch c.Source {
	case store.OverlaySourceUpload:
		c.DeviceFolder = ""
	case store.OverlaySourceInit:
		if c.DeviceFolder == "" {
			return fmt.Errorf("%w: init content needs a device folder", store.ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: unknown overlay content source", store.ErrInvalid)
	}
	if !validSHA256(c.SHA256) || c.MediaType == "" || len(c.Data) == 0 || len(c.Data) > content.MaxBytes {
		return fmt.Errorf("%w: invalid overlay content", store.ErrInvalid)
	}
	if content.SHA256(c.Data) != c.SHA256 {
		return fmt.Errorf("%w: overlay content hash does not match", store.ErrInvalid)
	}
	return nil
}

func (s *Store) PutOverlayContent(ctx context.Context, c store.OverlayContent) error {
	if err := normalizeOverlayContent(&c); err != nil {
		return err
	}
	at := c.UploadedAt
	if at.IsZero() {
		at = now()
	}
	row := &overlayContentRow{SHA256: c.SHA256, MediaType: c.MediaType, Size: int64(len(c.Data)), Data: c.Data,
		Source: c.Source, DeviceFolder: c.DeviceFolder, UploadedAt: at.UTC(), UploadedBy: c.UploadedBy}
	if _, err := s.db.NewInsert().Model(row).Exec(ctx); err != nil {
		if isUnique(err) {
			return store.ErrExists
		}
		return err
	}
	return nil
}

// RegisterOverlayContent inserts content when its digest is new; when it exists, only its source and
// device folder change. The bytes and the time uploaded stay as they were.
func (s *Store) RegisterOverlayContent(ctx context.Context, c store.OverlayContent) error {
	if err := normalizeOverlayContent(&c); err != nil {
		return err
	}
	at := c.UploadedAt
	if at.IsZero() {
		at = now()
	}
	row := &overlayContentRow{SHA256: c.SHA256, MediaType: c.MediaType, Size: int64(len(c.Data)), Data: c.Data,
		Source: c.Source, DeviceFolder: c.DeviceFolder, UploadedAt: at.UTC(), UploadedBy: c.UploadedBy}
	if _, err := s.db.NewInsert().Model(row).Exec(ctx); err != nil {
		if !isUnique(err) {
			return err
		}
		res, err := s.db.NewUpdate().Model((*overlayContentRow)(nil)).Set("source = ?", c.Source).
			Set("device_folder = ?", c.DeviceFolder).Where("sha256 = ?", c.SHA256).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return store.ErrNotFound
		}
	}
	return nil
}

func (s *Store) GetOverlayContent(ctx context.Context, sha256 string) (store.OverlayContent, error) {
	var row overlayContentRow
	if err := s.db.NewSelect().Model(&row).Where("sha256 = ?", sha256).Scan(ctx); err != nil {
		return store.OverlayContent{}, notFound(err)
	}
	return row.content(), nil
}

func (s *Store) ListOverlayContents(ctx context.Context) ([]store.OverlayContent, error) {
	var rows []overlayContentRow
	if err := s.db.NewSelect().Model(&rows).OrderExpr("uploaded_at DESC, sha256").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]store.OverlayContent, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].content())
	}
	return out, nil
}

// DeleteOverlayContent removes unused content. The check and the delete are one transaction, and the
// foreign key refuses a delete that a binding made meanwhile.
func (s *Store) DeleteOverlayContent(ctx context.Context, sha256 string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		n, err := tx.NewSelect().Model((*overlayContentRow)(nil)).Where("sha256 = ?", sha256).Count(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return store.ErrNotFound
		}
		fromInit, err := tx.NewSelect().Model((*overlayContentRow)(nil)).Where("sha256 = ?", sha256).Where("source = ?", store.OverlaySourceInit).Exists(ctx)
		if err != nil {
			return err
		}
		if fromInit {
			return store.ErrOverlayContentFromInit
		}
		used, err := tx.NewSelect().Model((*overlayRow)(nil)).Where("content_sha256 = ?", sha256).Count(ctx)
		if err != nil {
			return err
		}
		if used > 0 {
			return store.ErrOverlayContentUsed
		}
		res, err := tx.NewDelete().Model((*overlayContentRow)(nil)).Where("sha256 = ?", sha256).Exec(ctx)
		if err != nil {
			if isFK(err) {
				return store.ErrOverlayContentUsed
			}
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return store.ErrNotFound
		}
		return nil
	})
}

func validOverlay(o store.Overlay) error {
	if o.PlanID == "" || o.PlanVersion < 1 || o.Adapter == "" || o.RecipeModel == "" || o.RecipeID == "" ||
		!validSHA256(o.OutputSHA256) || !validSHA256(o.ContentSHA256) {
		return fmt.Errorf("%w: invalid overlay", store.ErrInvalid)
	}
	return nil
}

// PutOverlay stores or replaces the binding of a plan. The content it names must exist.
func (s *Store) PutOverlay(ctx context.Context, o store.Overlay) error {
	if err := validOverlay(o); err != nil {
		return err
	}
	exists, err := s.db.NewSelect().Model((*overlayContentRow)(nil)).Where("sha256 = ?", o.ContentSHA256).Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return store.ErrNotFound
	}
	at := o.CreatedAt
	if at.IsZero() {
		at = now()
	}
	row := &overlayRow{PlanID: o.PlanID, PlanVersion: o.PlanVersion, Adapter: o.Adapter,
		RecipeModel: o.RecipeModel, RecipeStockVersion: o.RecipeStockVersion, RecipeID: o.RecipeID,
		OutputSHA256: o.OutputSHA256, ContentSHA256: o.ContentSHA256, CreatedAt: at.UTC(), CreatedBy: o.CreatedBy}
	_, err = s.db.NewInsert().Model(row).On("CONFLICT (plan_id) DO UPDATE").
		Set("plan_version = EXCLUDED.plan_version").Set("adapter = EXCLUDED.adapter").
		Set("recipe_model = EXCLUDED.recipe_model").Set("recipe_stock_version = EXCLUDED.recipe_stock_version").
		Set("recipe_id = EXCLUDED.recipe_id").Set("output_sha256 = EXCLUDED.output_sha256").
		Set("content_sha256 = EXCLUDED.content_sha256").Set("created_at = EXCLUDED.created_at").
		Set("created_by = EXCLUDED.created_by").Exec(ctx)
	if err != nil {
		if isFK(err) {
			return store.ErrNotFound
		}
		return err
	}
	return nil
}

func (s *Store) GetOverlay(ctx context.Context, planID string) (store.Overlay, error) {
	var row overlayRow
	if err := s.db.NewSelect().Model(&row).Where("plan_id = ?", planID).Scan(ctx); err != nil {
		return store.Overlay{}, notFound(err)
	}
	return row.overlay(), nil
}

func (s *Store) ListOverlays(ctx context.Context) ([]store.Overlay, error) {
	var rows []overlayRow
	if err := s.db.NewSelect().Model(&rows).OrderExpr("plan_id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]store.Overlay, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].overlay())
	}
	return out, nil
}

func (s *Store) DeleteOverlay(ctx context.Context, planID string) error {
	res, err := s.db.NewDelete().Model((*overlayRow)(nil)).Where("plan_id = ?", planID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}
