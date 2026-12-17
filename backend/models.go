package main

import "time"

// Domain state constants — enforced centrally in backend services.
const (
	SessionStatusActive         = "ACTIVE"
	SessionStatusCheckoutLocked = "CHECKOUT_LOCKED"
	SessionStatusPaid           = "PAID"
	SessionStatusClosed         = "CLOSED"
	SessionStatusAbandoned      = "ABANDONED"

	CartStatusOpen      = "OPEN"
	CartStatusLocked    = "LOCKED"
	CartStatusSubmitted = "SUBMITTED"
	CartStatusDiscarded = "DISCARDED"

	OrderStatusNew       = "NEW"
	OrderStatusPreparing = "PREPARING"
	OrderStatusReady     = "READY"
	OrderStatusServed    = "SERVED"
	OrderStatusCancelled = "CANCELLED"

	BillStatusGenerated      = "GENERATED"
	BillStatusAwaitingCash   = "AWAITING_CASH"
	BillStatusPaymentPending = "PAYMENT_PENDING"
	BillStatusPaid           = "PAID"
	BillStatusVoided         = "VOIDED"
	BillStatusRefunded       = "REFUNDED"

	PaymentStatusPending   = "PENDING"
	PaymentStatusSucceeded = "SUCCEEDED"
	PaymentStatusFailed    = "FAILED"
	PaymentStatusTimedOut  = "TIMED_OUT"
	PaymentStatusCancelled = "CANCELLED"
	PaymentStatusRefunded  = "REFUNDED"

	PhysicalTableAvailable    = "AVAILABLE"
	PhysicalTableNeedsCleaning = "NEEDS_CLEANING"
	PhysicalTableOutOfService = "OUT_OF_SERVICE"

	FloorStatusAvailable      = "AVAILABLE"
	FloorStatusOccupied       = "OCCUPIED"
	FloorStatusReadyToServe   = "READY_TO_SERVE"
	FloorStatusBillGenerated  = "BILL_GENERATED"
	FloorStatusPaymentPending = "PAYMENT_PENDING"
	FloorStatusAwaitingCash   = "AWAITING_CASH"
	FloorStatusPaid           = "PAID"
	FloorStatusNeedsCleaning  = "NEEDS_CLEANING"
	FloorStatusOutOfService   = "OUT_OF_SERVICE"

	RoleAdmin   = "ADMIN"
	RoleManager = "MANAGER"
	RoleCashier = "CASHIER"
	RoleKitchen = "KITCHEN"
	RoleWaiter  = "WAITER"
)

type Organisation struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	IsActive bool   `json:"isActive"`
}

type Branch struct {
	ID                       int64  `json:"id"`
	OrganisationID           int64  `json:"organisationId"`
	Name                     string `json:"name"`
	Code                     string `json:"code"`
	Address                  string `json:"address"`
	Phone                    string `json:"phone"`
	Email                    string `json:"email"`
	OpeningHours             string `json:"openingHours"`
	Timezone                 string `json:"timezone"`
	Currency                 string `json:"currency"`
	CurrencySymbol           string `json:"currencySymbol"`
	TaxRateBps               int    `json:"taxRateBps"`
	ServiceChargeBps         int    `json:"serviceChargeBps"`
	DiscountEnabled          bool   `json:"discountEnabled"`
	SessionInactivityMinutes int    `json:"sessionInactivityMinutes"`
	IsActive                 bool   `json:"isActive"`
}

type StaffUser struct {
	ID             int64  `json:"id"`
	OrganisationID int64  `json:"organisationId"`
	BranchID       int64  `json:"branchId"`
	Username       string `json:"username"`
	FullName       string `json:"fullName"`
	Role           string `json:"role"`
	IsDemoAccount  bool   `json:"isDemoAccount"`
	IsActive       bool   `json:"isActive"`
}

type RestaurantTable struct {
	ID             int64  `json:"id"`
	OrganisationID int64  `json:"organisationId"`
	BranchID       int64  `json:"branchId"`
	TableNumber    int    `json:"tableNumber"`
	Label          string `json:"label"`
	Capacity       int    `json:"capacity"`
	QRToken        string `json:"qrToken"`
	PinCode        string `json:"pinCode,omitempty"`
	IsDemoPin      bool   `json:"isDemoPin"`
	PhysicalStatus string `json:"physicalStatus"`
	IsActive       bool   `json:"isActive"`
	CustomerURL    string `json:"customerUrl,omitempty"`
}

type MenuCategory struct {
	ID          int64  `json:"id"`
	BranchID    int64  `json:"branchId"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	SortOrder   int    `json:"sortOrder"`
	IsActive    bool   `json:"isActive"`
}

type Modifier struct {
	ID              int64  `json:"id"`
	GroupID         int64  `json:"groupId"`
	Name            string `json:"name"`
	PriceDeltaPaise int64  `json:"priceDeltaPaise"`
	IsAvailable     bool   `json:"isAvailable"`
	SortOrder       int    `json:"sortOrder"`
}

type ModifierGroup struct {
	ID            int64      `json:"id"`
	BranchID      int64      `json:"branchId"`
	Name          string     `json:"name"`
	SelectionType string     `json:"selectionType"`
	IsActive      bool       `json:"isActive"`
	Modifiers     []Modifier `json:"modifiers"`
}

type MenuItem struct {
	ID              int64           `json:"id"`
	BranchID        int64           `json:"branchId"`
	CategoryID      int64           `json:"categoryId"`
	CategoryName    string          `json:"categoryName,omitempty"`
	Name            string          `json:"name"`
	Slug            string          `json:"slug"`
	Description     string          `json:"description"`
	PricePaise      int64           `json:"pricePaise"`
	TaxRateBps      *int            `json:"taxRateBps,omitempty"`
	EffectiveTaxBps int             `json:"effectiveTaxBps"`
	PrepTimeMinutes int             `json:"prepTimeMinutes"`
	IsVeg           bool            `json:"isVeg"`
	IsAvailable     bool            `json:"isAvailable"`
	StockQty        *int            `json:"stockQty,omitempty"`
	ImageURL        string          `json:"imageUrl"`
	SortOrder       int             `json:"sortOrder"`
	ModifierGroups  []ModifierGroup `json:"modifierGroups,omitempty"`
	ModifierGroupIDs []int64        `json:"modifierGroupIds,omitempty"`
}

type TableSession struct {
	ID               int64      `json:"id"`
	OrganisationID   int64      `json:"organisationId"`
	BranchID         int64      `json:"branchId"`
	TableID          int64      `json:"tableId"`
	Status           string     `json:"status"`
	StartedByType    string     `json:"startedByType"`
	OrderRoundsCount int        `json:"orderRoundsCount"`
	Version          int64      `json:"version"`
	LastActivityAt   time.Time  `json:"lastActivityAt"`
	ClosedAt         *time.Time `json:"closedAt,omitempty"`
	ClosedReason     string     `json:"closedReason,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
}

type CartItemModifier struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	PriceDeltaPaise int64  `json:"priceDeltaPaise"`
}

type CartItem struct {
	ID                  int64              `json:"id"`
	CartID              int64              `json:"cartId"`
	MenuItemID          int64              `json:"menuItemId"`
	ItemName            string             `json:"itemName"`
	ImageURL            string             `json:"imageUrl"`
	IsVeg               bool               `json:"isVeg"`
	IsAvailable         bool               `json:"isAvailable"`
	Quantity            int                `json:"quantity"`
	ModifierIDs         []int64            `json:"modifierIds"`
	Modifiers           []CartItemModifier `json:"modifiers"`
	SpecialInstructions string             `json:"specialInstructions"`
	UnitPricePaise      int64              `json:"unitPricePaise"`
	ModifiersTotalPaise int64              `json:"modifiersTotalPaise"`
	LineTotalPaise      int64              `json:"lineTotalPaise"`
}

type Cart struct {
	ID            int64      `json:"id"`
	SessionID     int64      `json:"sessionId"`
	Status        string     `json:"status"`
	Version       int64      `json:"version"`
	Items         []CartItem `json:"items"`
	ItemCount     int        `json:"itemCount"`
	SubtotalPaise int64      `json:"subtotalPaise"`
}

type OrderItemModifier struct {
	ID              int64  `json:"id"`
	ModifierID      int64  `json:"modifierId"`
	Name            string `json:"name"`
	PriceDeltaPaise int64  `json:"priceDeltaPaise"`
}

type OrderItem struct {
	ID                  int64               `json:"id"`
	OrderID             int64               `json:"orderId"`
	MenuItemID          int64               `json:"menuItemId"`
	ItemName            string              `json:"itemName"`
	CategoryName        string              `json:"categoryName"`
	IsVeg               bool                `json:"isVeg"`
	UnitPricePaise      int64               `json:"unitPricePaise"`
	ModifiersTotalPaise int64               `json:"modifiersTotalPaise"`
	Quantity            int                 `json:"quantity"`
	TaxRateBps          int                 `json:"taxRateBps"`
	LineSubtotalPaise   int64               `json:"lineSubtotalPaise"`
	LineTaxPaise        int64               `json:"lineTaxPaise"`
	LineTotalPaise      int64               `json:"lineTotalPaise"`
	SpecialInstructions string              `json:"specialInstructions"`
	Status              string              `json:"status"`
	CancelReason        string              `json:"cancelReason,omitempty"`
	Modifiers           []OrderItemModifier `json:"modifiers"`
}

type Order struct {
	ID            int64       `json:"id"`
	BranchID      int64       `json:"branchId"`
	TableID       int64       `json:"tableId"`
	TableNumber   int         `json:"tableNumber"`
	TableLabel    string      `json:"tableLabel"`
	SessionID     int64       `json:"sessionId"`
	OrderNumber   int64       `json:"orderNumber"`
	RoundNumber   int         `json:"roundNumber"`
	Source        string      `json:"source"`
	Status        string      `json:"status"`
	SubtotalPaise int64       `json:"subtotalPaise"`
	TaxPaise      int64       `json:"taxPaise"`
	TotalPaise    int64       `json:"totalPaise"`
	CancelReason  string      `json:"cancelReason,omitempty"`
	PreparingAt   *time.Time  `json:"preparingAt,omitempty"`
	ReadyAt       *time.Time  `json:"readyAt,omitempty"`
	ServedAt      *time.Time  `json:"servedAt,omitempty"`
	CancelledAt   *time.Time  `json:"cancelledAt,omitempty"`
	CreatedAt     time.Time   `json:"createdAt"`
	ServerNow     time.Time   `json:"serverNow"`
	Items         []OrderItem `json:"items"`
}

type BillItem struct {
	ID                  int64  `json:"id"`
	OrderID             int64  `json:"orderId"`
	OrderItemID         int64  `json:"orderItemId"`
	ItemName            string `json:"itemName"`
	ModifiersSummary    string `json:"modifiersSummary"`
	Quantity            int    `json:"quantity"`
	UnitPricePaise      int64  `json:"unitPricePaise"`
	ModifiersTotalPaise int64  `json:"modifiersTotalPaise"`
	TaxRateBps          int    `json:"taxRateBps"`
	LineSubtotalPaise   int64  `json:"lineSubtotalPaise"`
	LineTaxPaise        int64  `json:"lineTaxPaise"`
	LineTotalPaise      int64  `json:"lineTotalPaise"`
}

type PaymentAttempt struct {
	ID             int64      `json:"id"`
	BillID         int64      `json:"billId"`
	Method         string     `json:"method"`
	Provider       string     `json:"provider"`
	Status         string     `json:"status"`
	AmountPaise    int64      `json:"amountPaise"`
	TransactionRef string     `json:"transactionRef,omitempty"`
	FailureReason  string     `json:"failureReason,omitempty"`
	IsSimulated    bool       `json:"isSimulated"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

type Bill struct {
	ID                 int64            `json:"id"`
	BranchID           int64            `json:"branchId"`
	TableID            int64            `json:"tableId"`
	TableNumber        int              `json:"tableNumber"`
	TableLabel         string           `json:"tableLabel"`
	SessionID          int64            `json:"sessionId"`
	BillNumber         int64            `json:"billNumber"`
	Status             string           `json:"status"`
	SubtotalPaise      int64            `json:"subtotalPaise"`
	DiscountPaise      int64            `json:"discountPaise"`
	ServiceChargePaise int64            `json:"serviceChargePaise"`
	TaxPaise           int64            `json:"taxPaise"`
	GrandTotalPaise    int64            `json:"grandTotalPaise"`
	PaidMethod         string           `json:"paidMethod,omitempty"`
	PaidReference      string           `json:"paidReference,omitempty"`
	PaidAt             *time.Time       `json:"paidAt,omitempty"`
	Version            int64            `json:"version"`
	CreatedAt          time.Time        `json:"createdAt"`
	Items              []BillItem       `json:"items"`
	PaymentAttempts    []PaymentAttempt `json:"paymentAttempts"`
}

type FloorTableSummary struct {
	Table          RestaurantTable `json:"table"`
	FloorStatus    string          `json:"floorStatus"`
	Session        *TableSession   `json:"session,omitempty"`
	ActiveOrders   int             `json:"activeOrders"`
	NewCount       int             `json:"newCount"`
	PreparingCount int             `json:"preparingCount"`
	ReadyCount     int             `json:"readyCount"`
	ServedCount    int             `json:"servedCount"`
	CartItemCount  int             `json:"cartItemCount"`
	Bill           *Bill           `json:"bill,omitempty"`
	LastActivityAt *time.Time      `json:"lastActivityAt,omitempty"`
	IsAbandoned    bool            `json:"isAbandoned"`
}

type AuditLogEntry struct {
	ID             int64     `json:"id"`
	OrganisationID int64     `json:"organisationId"`
	BranchID       int64     `json:"branchId"`
	ActorType      string    `json:"actorType"`
	ActorUserID    *int64    `json:"actorUserId,omitempty"`
	ActorName      string    `json:"actorName,omitempty"`
	ActorSessionID *int64    `json:"actorSessionId,omitempty"`
	ActionType     string    `json:"actionType"`
	EntityType     string    `json:"entityType"`
	EntityID       *int64    `json:"entityId,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	Metadata       any       `json:"metadata"`
	CreatedAt      time.Time `json:"createdAt"`
}
