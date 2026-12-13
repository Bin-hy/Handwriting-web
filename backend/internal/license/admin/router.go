package admin

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/platform/health"
)

func NewRouter(auth *Auth, h *Handlers) http.Handler {
	r := chi.NewRouter()
	r.Get("/healthz", health.Handler("license-service"))

	authHandler := NewAuthHandler(auth, func(ctx context.Context, r *http.Request, action, targetID string) error {
		return h.audit(ctx, r, "", action, "admin_user", targetID, nil, nil)
	})
	r.Route("/admin/api/v1", func(r chi.Router) {
		r.Post("/auth/login", authHandler.Login)

		r.Group(func(r chi.Router) {
			r.Use(auth.Middleware)
			r.Use(CSRFMiddleware)

			r.Get("/auth/me", authHandler.Me)
			r.Post("/auth/logout", authHandler.Logout)
			r.Post("/auth/reauth", authHandler.Reauth)
			r.With(RequireReauth(auth)).Post("/auth/password", authHandler.ChangePassword)
			r.With(RequireReauth(auth)).Post("/auth/totp/setup", authHandler.SetupTOTP)
			r.With(RequireReauth(auth)).Post("/auth/totp/confirm", authHandler.ConfirmTOTP)
			r.With(RequireReauth(auth)).Post("/auth/totp/disable", authHandler.DisableTOTP)

			r.Get("/products", h.ListProducts)
			r.With(Require(PermProductManage)).Post("/products", h.CreateProduct)
			r.With(Require(PermProductManage)).Put("/products/{id}", h.UpdateProduct)
			r.Get("/products/{id}/skus", h.ListSKUs)
			r.With(Require(PermProductManage)).Post("/products/{id}/skus", h.CreateSKU)
			r.With(Require(PermProductManage)).Put("/skus/{id}", h.UpdateSKU)
			r.Get("/products/{id}/clients", h.ListClients)
			r.With(RequireReauth(auth), Require(PermProductManage)).Post("/products/{id}/clients", h.CreateClient)
			r.With(RequireReauth(auth), Require(PermProductManage)).Post("/clients/{id}/rotate", h.RotateClientSecret)
			r.With(Require(PermProductManage)).Post("/clients/{id}/status", h.SetClientStatus)

			r.Get("/key-templates", h.ListTemplates)
			r.With(Require(PermTemplateManage)).Post("/key-templates", h.CreateTemplate)
			r.With(Require(PermTemplateManage)).Put("/key-templates/{id}", h.UpdateTemplate)

			r.Get("/key-batches", h.ListBatches)
			r.With(RequireReauth(auth), Require(PermKeyGenerate)).Post("/key-batches", h.CreateBatch)
			r.Get("/key-batches/{id}", h.GetBatch)
			r.With(RequireReauth(auth), Require(PermKeyExport)).Post("/key-batches/{id}/export", h.ExportBatch)

			r.Get("/keys", h.ListKeys)
			r.Get("/keys/{id}", h.GetKey)
			r.With(RequireReauth(auth), Require(PermKeyRevoke)).Post("/keys/{id}/revoke", h.RevokeKey)
			r.With(RequireReauth(auth), Require(PermKeyRevoke)).Post("/keys/{id}/extend", h.ExtendKey)
			r.With(RequireReauth(auth), Require(PermKeyRevoke)).Post("/keys/{id}/add-uses", h.AddKeyUses)

			r.Get("/dashboard", h.Dashboard)
			r.Get("/stats", h.Stats)
			r.With(Require(PermAuditRead)).Get("/audit", h.ListAudit)
			r.With(Require(PermAuditRead)).Get("/redemptions", h.ListRedemptions)
			r.Get("/card-pool", h.ListCardPool)
			r.With(Require(PermOrderManage)).Post("/card-pool/{batchId}/mark-uploaded", h.MarkBatchUploaded)
			r.With(RequireReauth(auth), Require(PermOrderManage)).Post("/card-pool/{batchId}/sold", h.BackfillSold)
			r.With(RequireReauth(auth), Require(PermOrderManage)).Post("/card-pool/{batchId}/unsold", h.UnmarkSold)
			r.With(Require(PermSupportRead)).Get("/support", h.SupportLookup)

			r.Get("/orders", h.ListOrders)
			r.With(Require(PermOrderManage)).Post("/orders/import", h.ImportOrders)
			r.With(Require(PermOrderManage)).Post("/orders/{id}/bind", h.BindOrder)
			r.With(Require(PermOrderManage)).Post("/orders/{id}/refund", h.RefundOrder)

			r.With(Require(PermAssetManage)).Get("/fonts", h.ListFonts)
			r.With(Require(PermAssetManage)).Post("/fonts", h.CreateFont)
			r.With(Require(PermAssetManage)).Get("/fonts/{id}", h.GetFont)
			r.With(Require(PermAssetManage)).Patch("/fonts/{id}", h.UpdateFont)
			r.With(Require(PermAssetManage)).Delete("/fonts/{id}", h.DeleteFont)
			r.With(Require(PermAssetManage)).Post("/fonts/{id}/uploads", h.RequestFontUpload)
			r.With(Require(PermAssetManage)).Post("/fonts/{id}/uploads/complete", h.CompleteFontUpload)
			r.With(Require(PermAssetManage)).Post("/fonts/{id}/publish", h.PublishFont)
			r.With(Require(PermAssetManage)).Post("/fonts/{id}/unpublish", h.UnpublishFont)

			r.With(Require(PermAdminManage)).Get("/admins", h.ListAdmins)
			r.With(Require(PermAdminManage)).Post("/admins", h.CreateAdmin)
			r.With(Require(PermAdminManage)).Post("/admins/{id}/status", h.SetAdminStatus)
			r.With(Require(PermAdminManage)).Post("/admins/{id}/reset-password", h.ResetAdminPassword)
			r.With(RequireReauth(auth), Require(PermAdminManage)).Post("/admins/{id}/reset-totp", h.ResetAdminTOTP)

			r.Get("/settings", h.GetSettings)
			r.With(Require(PermSettingsWrite)).Put("/settings", h.PutSettings)
		})
	})
	return r
}
