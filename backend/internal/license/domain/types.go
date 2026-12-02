package domain

import "time"

type KeyStatus string

const (
	KeyStatusActive    KeyStatus = "active"
	KeyStatusExhausted KeyStatus = "exhausted"
	KeyStatusExpired   KeyStatus = "expired"
	KeyStatusRevoked   KeyStatus = "revoked"
)

type QuotaKind string

const (
	QuotaOneTime     QuotaKind = "one_time"
	QuotaLimitedUses QuotaKind = "limited_uses"
	QuotaLimitedTime QuotaKind = "limited_time"
	QuotaCombo       QuotaKind = "combo"
)

type BatchStatus string

const (
	BatchGenerated   BatchStatus = "generated"
	BatchUploaded    BatchStatus = "uploaded"
	BatchPartialSold BatchStatus = "partial_sold"
	BatchSoldOut     BatchStatus = "sold_out"
	BatchVoid        BatchStatus = "void"
)

type ReservationStatus string

const (
	ReservationReserved  ReservationStatus = "reserved"
	ReservationCommitted ReservationStatus = "committed"
	ReservationReleased  ReservationStatus = "released"
)

type RedemptionStatus string

const (
	RedemptionReserved RedemptionStatus = "reserved"
	RedemptionSuccess  RedemptionStatus = "success"
	RedemptionFailed   RedemptionStatus = "failed"
)

type OrderStatus string

const (
	OrderPending  OrderStatus = "pending"
	OrderPaid     OrderStatus = "paid"
	OrderRefunded OrderStatus = "refunded"
	OrderClosed   OrderStatus = "closed"
)

type AdminRole string

const (
	RoleSuperAdmin AdminRole = "super_admin"
	RoleOperator   AdminRole = "operator"
	RoleSupport    AdminRole = "support"
	RoleAuditor    AdminRole = "auditor"
)

type Product struct {
	ID        string
	Code      string
	Name      string
	KeyPrefix string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type SKU struct {
	ID         string
	ProductID  string
	Code       string
	Name       string
	PriceCents int
	Currency   string
	Status     string
	Metadata   []byte
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type ServiceClient struct {
	ID         string
	ProductID  string
	Name       string
	ClientID   string
	SecretHash []byte
	Status     string
	LastUsedAt *time.Time
	CreatedAt  time.Time
}

type KeyTemplate struct {
	ID             string
	ProductID      string
	Name           string
	QuotaKind      QuotaKind
	ValidityDays   *int
	MaxUses        *int64
	DailyExportCap int
	DailyPageCap   int
	MaxPagesPerJob int
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type KeyBatch struct {
	ID         string
	ProductID  string
	SKUID      string
	TemplateID string
	Quantity   int
	Note       string
	Status     BatchStatus
	CreatedBy  string
	CreatedAt  time.Time
}

type LicenseKey struct {
	ID                  string
	ProductID           string
	BatchID             string
	SKUID               string
	KeyHash             []byte
	KeyCiphertext       []byte
	KeyEncVersion       int
	KeyPrefix           string
	KeyLast4            string
	Status              KeyStatus
	ExpiresAt           *time.Time
	RemainingUses       *int64
	DailyExportCap      int
	DailyPageCap        int
	MaxPagesPerJob      int
	ActiveReservationID *string
	RevokedAt           *time.Time
	RevokedBy           *string
	RevokeReason        *string
	SoldAt              *time.Time
	SoldSource          string
	SoldOrderID         *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type Reservation struct {
	ID             string
	ProductID      string
	KeyID          string
	JobID          string
	IdempotencyKey string
	Pages          int
	Status         ReservationStatus
	ExpiresAt      time.Time
	CreatedAt      time.Time
	CommittedAt    *time.Time
	ReleasedAt     *time.Time
	ReleaseReason  *string
}

type Redemption struct {
	ID            string
	ProductID     string
	KeyID         string
	ReservationID string
	JobID         string
	IP            string
	UserAgent     string
	Pages         int
	Status        RedemptionStatus
	ErrorCode     *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Order struct {
	ID          string
	ProductID   string
	OrderNo     string
	SKUID       *string
	AmountCents int
	PaidAt      *time.Time
	Status      OrderStatus
	KeyID       *string
	BuyerNote   string
	ImportID    *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type AdminUser struct {
	ID                   string
	Username             string
	PasswordHash         string
	TOTPSecretCiphertext []byte
	Role                 AdminRole
	Status               string
	FailedAttempts       int
	LockedUntil          *time.Time
	LastLoginAt          *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type AuditLog struct {
	ID         string
	ProductID  string
	ActorType  string
	ActorID    string
	Action     string
	TargetType string
	TargetID   string
	BeforeJSON []byte
	AfterJSON  []byte
	IP         string
	CreatedAt  time.Time
}

type CardPoolExport struct {
	ID         string
	BatchID    string
	Count      int
	ExportedBy string
	IP         string
	CreatedAt  time.Time
}
