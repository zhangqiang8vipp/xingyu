package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/space"
	"github.com/xingyu/engine/internal/storage"
)

func TestBlobAccessHardeningLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live blob access hardening test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := config.Load()
	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect migrator db: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	defer appPool.Close()
	authSvc := auth.NewService(appPool, adminPool)

	suffix := domain.RandomHex(5)
	tenantID := domain.NewID()
	otherTenantID := domain.NewID()
	userA := domain.NewID()
	userB := domain.NewID()
	userC := domain.NewID()
	wsID := domain.NewID()
	spaceID := domain.NewID()

	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1,$2,$3,'personal'), ($4,$5,$6,'personal')`,
		tenantID, "blob-"+suffix, "Blob Test", otherTenantID, "blob-other-"+suffix, "Blob Other"); err != nil {
		t.Fatalf("insert tenants: %v", err)
	}
	for _, p := range []struct {
		id     uuid.UUID
		handle string
	}{
		{userA, "blob-a-" + suffix}, {userB, "blob-b-" + suffix}, {userC, "blob-c-" + suffix},
	} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1,'user',$2,$3,$4)`,
			p.id, p.handle, p.handle, p.handle+"@xingyu.local"); err != nil {
			t.Fatalf("insert principal: %v", err)
		}
	}
	defer func() {
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = ANY($1)`, []uuid.UUID{tenantID, otherTenantID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = ANY($1)`, []uuid.UUID{userA, userB, userC})
	}()

	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO workspaces (id, tenant_id, workspace_type, slug, name, owner_principal_id) VALUES ($1,$2,'personal','ws-blob','Blob WS',$3)`, wsID, tenantID, userA); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO spaces (id, tenant_id, workspace_id, slug, name, description) VALUES ($1,$2,$3,'blob-space','附件空间','blob acl')`, spaceID, tenantID, wsID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO space_closure (tenant_id, ancestor_id, descendant_id, depth) VALUES ($1,$2,$2,0)`, tenantID, spaceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source) VALUES ($1,$2,'user',$3,'space',$4,'editor','allow','direct')`, domain.NewID(), tenantID, userA, spaceID)
		return err
	}); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	catalog, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	store, err := storage.NewLocalVolumeStore(t.TempDir())
	if err != nil {
		t.Fatalf("local store: %v", err)
	}
	blobSvc := storage.NewService(appPool, store, 1<<20)
	docSvc := doc.NewService(appPool, authSvc, catalog)
	router := NewRouter(Services{
		AppPool: appPool, AdminPool: adminPool, Auth: authSvc, Space: space.NewService(appPool, authSvc, 8),
		Doc: docSvc, Blob: blobSvc,
	})
	srv := httptest.NewServer(router)
	defer srv.Close()

	tokenA := issueTestPAT(t, ctx, authSvc, tenantID, userA, "a")
	tokenB := issueTestPAT(t, ctx, authSvc, tenantID, userB, "b")
	tokenC := issueTestPAT(t, ctx, authSvc, otherTenantID, userC, "c")

	pcA := &domain.PrincipalContext{TenantID: tenantID, ActorID: userA, ActorType: "user"}
	pcB := &domain.PrincipalContext{TenantID: tenantID, ActorID: userB, ActorType: "user"}

	png1x1 := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}

	// 1. Another user in the same tenant must not finalize someone else's pending upload session.
	pendingSess, err := blobSvc.CreateUploadSession(ctx, pcA, "pending.png")
	if err != nil {
		t.Fatalf("create pending session: %v", err)
	}
	if _, err := blobSvc.WriteAndFinalize(ctx, pcB, pendingSess.ID, bytes.NewReader(png1x1), false); err == nil {
		t.Fatalf("expected cross-uploader finalize to be rejected")
	}
	blob, err := blobSvc.WriteAndFinalize(ctx, pcA, pendingSess.ID, bytes.NewReader(png1x1), false)
	if err != nil {
		t.Fatalf("owner finalize failed after foreign attempt: %v", err)
	}

	blobURL := srv.URL + "/api/v1/blobs/" + blob.ID.String()
	get := func(token string) int {
		req, _ := http.NewRequest("GET", blobURL, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET blob: %v", err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	// 2. Unreferenced blob: owner can read, same-tenant non-owner cannot, other tenant cannot, anonymous cannot.
	if got := get(tokenA); got != 200 {
		t.Fatalf("owner GET blob = %d, want 200", got)
	}
	if got := get(tokenB); got != 404 {
		t.Fatalf("non-owner GET unreferenced blob = %d, want 404", got)
	}
	if got := get(tokenC); got != 404 {
		t.Fatalf("other-tenant GET blob = %d, want 404", got)
	}
	if got := get(""); got != 401 {
		t.Fatalf("anonymous GET private blob = %d, want 401", got)
	}

	// 3. Referenced by a document in a space the caller can view.
	docRec, err := docSvc.Create(ctx, pcA, doc.CreateInput{
		SpaceID: spaceID, Slug: "blob-ref-" + suffix, Title: "Blob Ref", ContentMarkdown: "# ref", OwnershipType: "personal",
	})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO blob_refs (id, tenant_id, blob_id, document_id, document_version_id, block_id, purpose) VALUES ($1,$2,$3,$4,$5,'blk-1','image')`,
			domain.NewID(), tenantID, blob.ID, docRec.ID, *docRec.HeadVersionID)
		return err
	}); err != nil {
		t.Fatalf("insert blob_ref: %v", err)
	}
	// Still denied without any ACL on the referencing space.
	if got := get(tokenB); got != 404 {
		t.Fatalf("ACL-less GET referenced blob = %d, want 404", got)
	}
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source) VALUES ($1,$2,'user',$3,'space',$4,'viewer','allow','direct')`,
			domain.NewID(), tenantID, userB, spaceID)
		return err
	}); err != nil {
		t.Fatalf("grant viewer: %v", err)
	}
	if got := get(tokenB); got != 200 {
		t.Fatalf("viewer GET referenced blob = %d, want 200", got)
	}
	if got := get(tokenC); got != 404 {
		t.Fatalf("other-tenant GET referenced blob = %d, want 404", got)
	}

	// 4. Withdrawing the referencing document revokes reader access while uploader keeps own access.
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE documents SET lifecycle_status = 'withdrawn' WHERE id = $1`, docRec.ID)
		return err
	}); err != nil {
		t.Fatalf("withdraw doc: %v", err)
	}
	if got := get(tokenB); got != 404 {
		t.Fatalf("viewer GET blob after doc withdraw = %d, want 404", got)
	}
	if got := get(tokenA); got != 200 {
		t.Fatalf("uploader GET blob after doc withdraw = %d, want 200", got)
	}
}
