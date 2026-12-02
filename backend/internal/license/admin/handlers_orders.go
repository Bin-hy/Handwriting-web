package admin

import (
	"encoding/csv"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"golang.org/x/text/encoding/simplifiedchinese"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/httpx"
	"handwriting/web/backend/internal/platform/id"
	"handwriting/web/backend/internal/platform/logging"
)

var keyInText = regexp.MustCompile(`\b[A-Za-z0-9]{2,6}(-[A-Za-z0-9]{4}){4}\b`)

type orderDTO struct {
	ID          string     `json:"id"`
	ProductID   string     `json:"product_id"`
	OrderNo     string     `json:"order_no"`
	SKUID       *string    `json:"sku_id,omitempty"`
	AmountCents int        `json:"amount_cents"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
	Status      string     `json:"status"`
	KeyID       *string    `json:"key_id,omitempty"`
	BuyerNote   string     `json:"buyer_note"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func toOrderDTO(o *domain.Order) orderDTO {
	return orderDTO{ID: o.ID, ProductID: o.ProductID, OrderNo: o.OrderNo, SKUID: o.SKUID,
		AmountCents: o.AmountCents, PaidAt: o.PaidAt, Status: string(o.Status), KeyID: o.KeyID,
		BuyerNote: o.BuyerNote, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt}
}

func (h *Handlers) ListOrders(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	orders, err := h.store.ListOrders(r.Context(), productID, status, limit, offset)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询订单失败")
		return
	}
	out := make([]orderDTO, 0, len(orders))
	for _, o := range orders {
		out = append(out, toOrderDTO(o))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset})
}

type importError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type importSummary struct {
	Total         int           `json:"total"`
	Matched       int           `json:"matched"`
	Unmatched     int           `json:"unmatched"`
	Duplicates    int           `json:"duplicates"`
	Committed     int           `json:"committed"`
	KeyMissing    int           `json:"key_missing"`
	AutoRevoked   int           `json:"auto_revoked"`
	ManualRefunds int           `json:"manual_refunds"`
	Errors        []importError `json:"errors"`
}

func (h *Handlers) ImportOrders(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	product, err := h.store.GetProduct(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "产品不存在")
		return
	}
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}

	if err := r.ParseMultipartForm(12 << 20); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "上传文件过大或格式错误")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "缺少 file 字段")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 10<<20+1))
	if err != nil || len(raw) > 10<<20 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "CSV 不能超过 10MB")
		return
	}
	text := string(raw)
	if !utf8.Valid(raw) {
		decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "无法识别文件编码")
			return
		}
		text = string(decoded)
	}
	text = strings.TrimPrefix(text, "\ufeff")

	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_CSV", "CSV 解析失败")
		return
	}
	if len(rows) < 2 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_CSV", "CSV 至少需要表头与一行数据")
		return
	}
	cols := mapOrderColumns(rows[0])
	if cols.orderNo < 0 || cols.sku < 0 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_CSV", "缺少订单号或 SKU 列")
		return
	}

	commit := r.URL.Query().Get("commit") == "true"
	summary := importSummary{Errors: []importError{}}
	now := h.now()

	for i, row := range rows[1:] {
		if len(summary.Errors) >= 20 {
			break
		}
		rowNo := i + 2
		if allEmpty(row) {
			continue
		}
		summary.Total++
		orderNo := cell(row, cols.orderNo)
		if orderNo == "" {
			summary.Errors = append(summary.Errors, importError{Row: rowNo, Message: "订单号为空"})
			summary.Unmatched++
			continue
		}

		var skuID *string
		skuCode := cell(row, cols.sku)
		if skuCode != "" {
			if sku, err := h.store.GetSKUByCode(r.Context(), productID, skuCode); err == nil {
				v := sku.ID
				skuID = &v
			}
		}
		if skuID == nil {
			summary.Unmatched++
			summary.Errors = append(summary.Errors, importError{Row: rowNo, Message: "SKU 未匹配: " + skuCode})
			continue
		}

		status := parseOrderStatus(cell(row, cols.status))
		amount := parseAmountCents(cell(row, cols.amount))
		paidAt := parseOrderTime(cell(row, cols.paidAt))
		note := cell(row, cols.note)
		keyRaw := cell(row, cols.key)
		if keyRaw == "" && note != "" {
			keyRaw = keyInText.FindString(note)
		}
		var keyID *string
		if keyRaw != "" {
			key, err := domain.Parse(keyRaw, product.KeyPrefix)
			if err != nil {
				summary.KeyMissing++
				summary.Errors = append(summary.Errors, importError{Row: rowNo, Message: "密钥格式无效"})
			} else if record, err := h.store.FindKeyByHash(r.Context(), productID, h.hasher.Hash(key.Normalized)); err == nil {
				v := record.ID
				keyID = &v
			} else {
				summary.KeyMissing++
				summary.Errors = append(summary.Errors, importError{Row: rowNo, Message: "密钥不存在"})
			}
		}
		summary.Matched++

		if _, err := h.store.GetOrderByNo(r.Context(), productID, orderNo); err == nil {
			summary.Duplicates++
			continue
		}
		if !commit {
			continue
		}

		order := &domain.Order{
			ID: id.New(), ProductID: productID, OrderNo: orderNo, SKUID: skuID,
			AmountCents: amount, PaidAt: paidAt, Status: status, KeyID: keyID,
			BuyerNote: logging.RedactKey(note), CreatedAt: now, UpdatedAt: now,
		}
		inserted, err := h.store.UpsertOrder(r.Context(), order)
		if err != nil {
			summary.Errors = append(summary.Errors, importError{Row: rowNo, Message: "写入订单失败"})
			continue
		}
		if !inserted {
			summary.Duplicates++
			continue
		}
		summary.Committed++
		if keyID != nil {
			if err := h.store.BindOrderKeyAndMarkSold(r.Context(), order.ID, *keyID, now); err != nil {
				summary.Errors = append(summary.Errors, importError{Row: rowNo, Message: "标记售出失败"})
			}
		}
		if status == domain.OrderRefunded && keyID != nil {
			key, err := h.store.GetKeyByID(r.Context(), *keyID)
			if err == nil && key.Status == domain.KeyStatusActive && key.ActiveReservationID == nil {
				if err := h.store.RevokeKey(r.Context(), key.ID, admin.ID, "refund:"+orderNo, now); err == nil {
					summary.AutoRevoked++
				}
			} else {
				summary.ManualRefunds++
			}
		}
	}

	_ = h.audit(r.Context(), r, productID, "order.import", "order_import", header.Filename, nil, map[string]any{
		"total": summary.Total, "matched": summary.Matched, "unmatched": summary.Unmatched,
		"duplicates": summary.Duplicates, "committed": summary.Committed, "commit": commit,
	})
	httpx.JSON(w, http.StatusOK, summary)
}

func (h *Handlers) BindOrder(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	orderID := chi.URLParam(r, "id")
	order, err := h.store.GetOrderByID(r.Context(), orderID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "订单不存在")
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := httpx.Decode(r, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "key 必填")
		return
	}
	product, err := h.store.GetProduct(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "产品不存在")
		return
	}
	key, err := domain.Parse(req.Key, product.KeyPrefix)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_KEY", "密钥格式无效")
		return
	}
	record, err := h.store.FindKeyByHash(r.Context(), productID, h.hasher.Hash(key.Normalized))
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "KEY_NOT_FOUND", "密钥不存在")
		return
	}
	if err := h.store.BindOrderKeyAndMarkSold(r.Context(), order.ID, record.ID, h.now()); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "绑定失败")
		return
	}
	order.KeyID = &record.ID
	_ = h.audit(r.Context(), r, productID, "order.bind", "order", order.ID, nil, map[string]any{"key_id": record.ID, "sold": true})
	httpx.JSON(w, http.StatusOK, toOrderDTO(order))
}

func (h *Handlers) RefundOrder(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	orderID := chi.URLParam(r, "id")
	order, err := h.store.GetOrderByID(r.Context(), orderID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "订单不存在")
		return
	}
	if order.Status == domain.OrderRefunded {
		httpx.Error(w, http.StatusBadRequest, "ALREADY_REFUNDED", "订单已退款")
		return
	}
	if err := h.store.MarkOrderStatus(r.Context(), orderID, domain.OrderRefunded); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新订单失败")
		return
	}
	autoRevoked := false
	manual := false
	if order.KeyID != nil {
		key, err := h.store.GetKeyByID(r.Context(), *order.KeyID)
		if err == nil && key.Status == domain.KeyStatusActive && key.ActiveReservationID == nil {
			if err := h.store.RevokeKey(r.Context(), key.ID, admin.ID, "refund:"+order.OrderNo, h.now()); err == nil {
				autoRevoked = true
			}
		} else {
			manual = true
		}
	}
	_ = h.audit(r.Context(), r, productID, "order.refund", "order", orderID, nil, map[string]any{
		"auto_revoked": autoRevoked, "manual": manual,
	})
	httpx.JSON(w, http.StatusOK, map[string]any{"order_id": orderID, "auto_revoked": autoRevoked, "manual": manual})
}

type orderColumns struct {
	orderNo, sku, amount, paidAt, status, key, note int
}

func mapOrderColumns(header []string) orderColumns {
	find := func(aliases ...string) int {
		for i, h := range header {
			clean := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
			for _, alias := range aliases {
				if clean == alias {
					return i
				}
			}
		}
		return -1
	}
	return orderColumns{
		orderNo: find("订单号", "order_no", "订单编号", "子订单号"),
		sku:     find("sku", "商品编码", "商家编码", "商品编号"),
		amount:  find("金额", "实付金额", "amount", "付款金额"),
		paidAt:  find("支付时间", "付款时间", "paid_at"),
		status:  find("状态", "订单状态", "status"),
		key:     find("密钥", "卡密", "key", "激活码"),
		note:    find("买家备注", "备注", "note", "留言"),
	}
}

func cell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func allEmpty(row []string) bool {
	for _, v := range row {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func parseOrderStatus(raw string) domain.OrderStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "已付款", "paid", "交易成功", "success":
		return domain.OrderPaid
	case "退款成功", "已退款", "refunded":
		return domain.OrderRefunded
	case "交易关闭", "closed":
		return domain.OrderClosed
	default:
		return domain.OrderPending
	}
}

func parseAmountCents(raw string) int {
	raw = strings.NewReplacer("¥", "", "￥", "", ",", "", " ", "").Replace(strings.TrimSpace(raw))
	if raw == "" {
		return 0
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return int(math.Round(f * 100))
}

func parseOrderTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006/01/02 15:04:05", "2006-01-02", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, raw, adminCST); err == nil {
			v := t.UTC()
			return &v
		}
	}
	return nil
}
