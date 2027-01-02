package templates

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func newTemplateTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	schema := `
CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT DEFAULT '', updated_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE templates (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT DEFAULT '',
	category TEXT DEFAULT 'Other',
	icon TEXT DEFAULT 'cube',
	tags_json TEXT DEFAULT '[]',
	version TEXT DEFAULT '1.0.0',
	compose_yaml TEXT NOT NULL,
	env_json TEXT DEFAULT '[]',
	notes TEXT DEFAULT '',
	created_at TEXT DEFAULT '',
	updated_at TEXT DEFAULT '',
	source TEXT NOT NULL DEFAULT 'custom',
	origin TEXT NOT NULL DEFAULT 'Custom',
	icon_url TEXT NOT NULL DEFAULT ''
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	return NewStore(db)
}

func TestStoreSeedsBuiltinsOnceAndAllowsDelete(t *testing.T) {
	store := newTemplateTestStore(t)
	ctx := context.Background()
	if err := store.SeedBuiltins(ctx); err != nil {
		t.Fatalf("seed builtins: %v", err)
	}
	items, err := store.List(ctx, "", "", "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) < 20 {
		t.Fatalf("expected curated catalog, got %d templates", len(items))
	}
	builtin := items[0]
	if builtin.Source != "builtin" || builtin.Origin == "" {
		t.Fatalf("unexpected seeded source/origin: %+v", builtin)
	}
	if err := store.Delete(ctx, builtin.ID); err != nil {
		t.Fatalf("delete builtin: %v", err)
	}
	if err := store.SeedBuiltins(ctx); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	if _, err := store.Get(ctx, builtin.ID); err == nil {
		t.Fatal("deleted builtin should not be restored on reseed")
	}
}

func TestStoreKeepsDuplicateNamesFromDifferentOrigins(t *testing.T) {
	store := newTemplateTestStore(t)
	ctx := context.Background()
	a, err := store.Save(ctx, Template{Name: "Nginx", Compose: "services:\n  web:\n    image: nginx\n", Category: "Networking", Origin: "Collection A"})
	if err != nil {
		t.Fatalf("save A: %v", err)
	}
	b, err := store.Save(ctx, Template{Name: "Nginx", Compose: "services:\n  web:\n    image: nginx:alpine\n", Category: "Networking", Origin: "Collection B"})
	if err != nil {
		t.Fatalf("save B: %v", err)
	}
	items, err := store.List(ctx, "", "", "nginx")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 2 || items[0].ID == items[1].ID || items[0].Origin == items[1].Origin {
		t.Fatalf("expected duplicate names with distinct origins, got %+v", items)
	}
	got, err := store.Get(ctx, a.ID)
	if err != nil || got.Origin != "Collection A" {
		t.Fatalf("get A failed: %+v %v", got, err)
	}
	updated, err := store.Save(ctx, Template{ID: a.ID, Name: "Nginx Proxy", Compose: "services:\n  web:\n    image: nginx\n", Category: "Networking", Origin: "Collection A"})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.ID != a.ID || updated.Source != "custom" {
		t.Fatalf("unexpected update result: %+v", updated)
	}
	if b.ID == "" {
		t.Fatal("missing B id")
	}
}

func TestStoreUpdateAllowsBuiltin(t *testing.T) {
	store := newTemplateTestStore(t)
	ctx := context.Background()
	if err := store.SeedBuiltins(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	items, _ := store.List(ctx, "All", "builtin", "")
	if len(items) == 0 {
		t.Fatal("no builtins")
	}
	orig := items[0]
	updated, err := store.Save(ctx, Template{
		ID: orig.ID, Name: orig.Name + " Edited", Compose: orig.Compose, Category: "Other",
		Origin: orig.Origin, Icon: orig.Icon, IconURL: orig.IconURL,
	})
	if err != nil {
		t.Fatalf("update builtin: %v", err)
	}
	if updated.Name != orig.Name+" Edited" || updated.Origin != orig.Origin || updated.Source != "builtin" {
		t.Fatalf("unexpected builtin update: %+v", updated)
	}
}

func TestStoreSaveValidatesIconURL(t *testing.T) {
	store := newTemplateTestStore(t)
	ctx := context.Background()
	for _, bad := range []string{"javascript:alert(1)", "http://example.com/a.png", "//evil.com/a.png", "data:image/svg+xml;base64,AAA"} {
		_, err := store.Save(ctx, Template{
			Name:     "Bad Icon",
			Compose:  "services:\n  web:\n    image: nginx\n",
			Category: "Other",
			IconURL:  bad,
		})
		if err == nil {
			t.Fatalf("expected iconUrl %q to be rejected", bad)
		}
	}
	if _, err := store.Save(ctx, Template{
		Name:     "Good HTTPS Icon",
		Compose:  "services:\n  web:\n    image: nginx\n",
		Category: "Other",
		IconURL:  "https://example.com/icon.png",
	}); err != nil {
		t.Fatalf("expected https iconUrl to pass, got %v", err)
	}
}

func TestStoreClearAndRestoreBuiltinsAndDeleteByOrigin(t *testing.T) {
	store := newTemplateTestStore(t)
	ctx := context.Background()
	if err := store.SeedBuiltins(ctx); err != nil {
		t.Fatalf("seed builtins: %v", err)
	}
	if _, err := store.Save(ctx, Template{
		Name:     "Custom App",
		Compose:  "services:\n  app:\n    image: nginx\n",
		Category: "Other",
		Origin:   "Team Feed",
	}); err != nil {
		t.Fatalf("save custom: %v", err)
	}
	origins, err := store.ListOrigins(ctx)
	if err != nil || len(origins) < 2 {
		t.Fatalf("expected multiple origins, got %v (%v)", origins, err)
	}
	deletedBuiltins, err := store.DeleteBySource(ctx, "builtin")
	if err != nil || deletedBuiltins < 40 {
		t.Fatalf("expected builtins deleted, got %d (%v)", deletedBuiltins, err)
	}
	// SeedBuiltins must not re-add cleared built-ins.
	if err := store.SeedBuiltins(ctx); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	builtinsAfterReseed, _ := store.List(ctx, "All", "builtin", "")
	if len(builtinsAfterReseed) != 0 {
		t.Fatalf("expected 0 builtins after reseed, got %d", len(builtinsAfterReseed))
	}
	// Custom template must survive clearing built-ins.
	customs, _ := store.List(ctx, "All", "custom", "")
	if len(customs) != 1 {
		t.Fatalf("expected custom template intact, got %d", len(customs))
	}
	// Explicit restore brings built-ins back without touching custom template.
	restored, err := store.RestoreBuiltins(ctx)
	if err != nil || restored != deletedBuiltins {
		t.Fatalf("expected %d restored, got %d (%v)", deletedBuiltins, restored, err)
	}
	// DeleteByOrigin removes only the matching collection.
	deletedOrigin, err := store.DeleteByOrigin(ctx, "Team Feed")
	if err != nil || deletedOrigin != 1 {
		t.Fatalf("expected 1 deleted for Team Feed, got %d (%v)", deletedOrigin, err)
	}
}
