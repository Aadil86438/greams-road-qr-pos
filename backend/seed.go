package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
)

type seedItemDef struct {
	CategorySlug string
	Name         string
	Slug         string
	Description  string
	PricePaise   int64
	PrepMinutes  int
	IsVeg        bool
	SortOrder    int
	AttachSweet  bool
	AttachAddon  bool
}

// SeedDatabase inserts initial Greams Road demo data idempotently.
func SeedDatabase(ctx context.Context, db *sql.DB, demoMode bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin seed tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	var orgID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO organisations (name, slug)
		VALUES ($1, $2)
		ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name
		RETURNING id
	`, "Fruit Shop on Greams Road", "fruit-shop-greams-road").Scan(&orgID)
	if err != nil {
		return fmt.Errorf("seed organisation: %w", err)
	}

	var branchID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO branches (
			organisation_id, name, code, address, phone, email,
			opening_hours, timezone, currency, currency_symbol, tax_rate_bps
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (organisation_id, code) DO UPDATE SET name = EXCLUDED.name
		RETURNING id
	`,
		orgID,
		"Greams Road Flagship",
		"GREAMS-01",
		"15, Greams Road, Thousand Lights, Chennai, Tamil Nadu 600006",
		"+91 44 2829 1995",
		"hello@fruitshopgreams.in",
		"09:30 AM - 11:30 PM",
		"Asia/Kolkata",
		"INR",
		"₹",
		500,
	).Scan(&branchID)
	if err != nil {
		return fmt.Errorf("seed branch: %w", err)
	}

	// Seed demo tables only if no tables exist yet for this branch.
	var tableCount int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM restaurant_tables WHERE branch_id = $1`, branchID).Scan(&tableCount); err != nil {
		return fmt.Errorf("count tables: %w", err)
	}
	if tableCount == 0 && demoMode {
		demoTables := []struct {
			Number int
			Label  string
			Cap    int
			Pin    string
		}{
			{1, "Table 1 · Courtyard", 4, "1111"},
			{2, "Table 2 · Window Alcove", 4, "2222"},
			{3, "Table 3 · Verandah", 6, "3333"},
		}
		for _, tbl := range demoTables {
			qrToken, tokenErr := generateRandomHex(16)
			if tokenErr != nil {
				err = tokenErr
				return fmt.Errorf("generate qr token: %w", err)
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO restaurant_tables (organisation_id, branch_id, table_number, label, capacity, qr_token, pin_code, is_demo_pin)
				VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE)
				ON CONFLICT (branch_id, table_number) DO NOTHING
			`, orgID, branchID, tbl.Number, tbl.Label, tbl.Cap, qrToken, tbl.Pin)
			if err != nil {
				return fmt.Errorf("seed table %d: %w", tbl.Number, err)
			}
		}
	}

	// Seed demo staff users idempotently.
	if demoMode {
		staffUsers := []struct {
			Username string
			FullName string
			Role     string
		}{
			{"admin", "Ananya Iyer (Owner)", RoleAdmin},
			{"manager", "Vikram Subramanian (Manager)", RoleManager},
			{"cashier", "Karthik Nair (Cashier)", RoleCashier},
			{"kitchen", "Chef Murugan (Kitchen)", RoleKitchen},
			{"waiter", "Praveen Kumar (Floor)", RoleWaiter},
		}
		for _, u := range staffUsers {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO users (organisation_id, branch_id, username, full_name, role, is_demo_account, is_active)
				VALUES ($1, $2, $3, $4, $5, TRUE, TRUE)
				ON CONFLICT (branch_id, username) DO NOTHING
			`, orgID, branchID, u.Username, u.FullName, u.Role)
			if err != nil {
				return fmt.Errorf("seed user %s: %w", u.Username, err)
			}
		}
	}

	// Seed categories idempotently.
	categories := []struct {
		Name        string
		Slug        string
		Description string
		SortOrder   int
	}{
		{"Signature Specials", "signature-specials", "Iconic Greams Road layered fruit creations and heritage blends", 1},
		{"100% Pure Fresh Juices", "fresh-juices", "Cold-pressed seasonal fruit juices with zero artificial preservatives", 2},
		{"Thick Shakes & Smoothies", "thick-shakes-smoothies", "Velvety shakes and nutritious fruit smoothies blended to order", 3},
		{"Desserts & Fruit Bowls", "desserts-fruit-bowls", "Chilled puddings, fresh-cut exotic bowls and ice cream pairings", 4},
		{"Quick Bites", "quick-bites", "Crisp café sandwiches and warm savoury toasts", 5},
	}

	catIDs := make(map[string]int64, len(categories))
	for _, c := range categories {
		var catID int64
		err = tx.QueryRowContext(ctx, `
			INSERT INTO menu_categories (organisation_id, branch_id, name, slug, description, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (branch_id, slug) DO UPDATE SET sort_order = EXCLUDED.sort_order
			RETURNING id
		`, orgID, branchID, c.Name, c.Slug, c.Description, c.SortOrder).Scan(&catID)
		if err != nil {
			return fmt.Errorf("seed category %s: %w", c.Slug, err)
		}
		catIDs[c.Slug] = catID
	}

	// Seed modifier groups and modifiers idempotently.
	var sweetGroupID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO modifier_groups (organisation_id, branch_id, name, selection_type)
		VALUES ($1, $2, 'Sweetness & Ice', 'MULTIPLE')
		ON CONFLICT (branch_id, name) DO UPDATE SET is_active = TRUE
		RETURNING id
	`, orgID, branchID).Scan(&sweetGroupID)
	if err != nil {
		return fmt.Errorf("seed sweetness group: %w", err)
	}

	var addonGroupID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO modifier_groups (organisation_id, branch_id, name, selection_type)
		VALUES ($1, $2, 'Indulgent Add-Ons', 'MULTIPLE')
		ON CONFLICT (branch_id, name) DO UPDATE SET is_active = TRUE
		RETURNING id
	`, orgID, branchID).Scan(&addonGroupID)
	if err != nil {
		return fmt.Errorf("seed addon group: %w", err)
	}

	mods := []struct {
		GroupID int64
		Name    string
		Delta   int64
		Sort    int
	}{
		{sweetGroupID, "No Sugar", 0, 1},
		{sweetGroupID, "Less Sugar", 0, 2},
		{sweetGroupID, "No Ice", 0, 3},
		{sweetGroupID, "Less Ice", 0, 4},
		{addonGroupID, "Add Vanilla Ice Cream", 4000, 1},
		{addonGroupID, "Extra Honey", 2000, 2},
	}
	for _, m := range mods {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO modifiers (organisation_id, branch_id, group_id, name, price_delta_paise, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (group_id, name) DO NOTHING
		`, orgID, branchID, m.GroupID, m.Name, m.Delta, m.Sort)
		if err != nil {
			return fmt.Errorf("seed modifier %s: %w", m.Name, err)
		}
	}

	// Exact Section 18 menu items — prices in paise.
	items := []seedItemDef{
		// Signature Specials
		{"signature-specials", "Jughead Special", "jughead-special", "Our legendary Greams Road layered fresh fruit medley crowned with rich cream and crunch.", 19000, 8, true, 1, true, true},
		{"signature-specials", "Roy's Folly", "roys-folly", "A cult-classic tropical fruit & cream fusion bursting with chilled orchard flavours.", 18000, 8, true, 2, true, true},
		{"signature-specials", "Mark's Favourite", "marks-favourite", "Velvety mixed berry and seasonal fruit blend crafted with house-chilled dairy.", 19500, 8, true, 3, true, true},
		{"signature-specials", "Wooster Special", "wooster-special", "Rich nut, fig and fresh fruit indulgence inspired by old Madras café afternoons.", 18500, 8, true, 4, true, true},
		{"signature-specials", "Alphonso Mango Cream", "alphonso-mango-cream", "Sun-ripened Alphonso mango pulp folded into velvety fresh cream and diced mango.", 21000, 7, true, 5, true, true},

		// 100% Pure Fresh Juices
		{"fresh-juices", "Watermelon Fresh Juice", "watermelon-fresh-juice", "Crisp, hydrating ruby-red watermelon pressed fresh to order.", 9000, 4, true, 1, true, true},
		{"fresh-juices", "Sweet Lime (Mosambi) Juice", "sweet-lime-mosambi-juice", "Bright, mildly sweet freshly squeezed mosambi citrus juice.", 10000, 5, true, 2, true, true},
		{"fresh-juices", "Pomegranate Pure Press", "pomegranate-pure-press", "Antioxidant-rich ruby pomegranate arils cold-pressed without dilution.", 14000, 6, true, 3, true, true},
		{"fresh-juices", "Pineapple Mint Cooler", "pineapple-mint-cooler", "Tangy golden pineapple crushed with garden-fresh mint leaves.", 11000, 5, true, 4, true, true},
		{"fresh-juices", "ABC Detox (Apple Beetroot Carrot)", "abc-detox", "Wholesome cold-pressed blend of crisp apple, earthy beetroot and sweet carrot.", 15000, 6, true, 5, true, true},

		// Thick Shakes & Smoothies
		{"thick-shakes-smoothies", "Belgian Chocolate Thick Shake", "belgian-chocolate-thick-shake", "Decadent dark Belgian cocoa spun with chilled cream into an ultra-thick shake.", 18000, 7, true, 1, true, true},
		{"thick-shakes-smoothies", "Tender Coconut Shake", "tender-coconut-shake", "Silky tender coconut malai blended with chilled coconut water and milk.", 17000, 6, true, 2, true, true},
		{"thick-shakes-smoothies", "Avocado Honey Smoothie", "avocado-honey-smoothie", "Creamy butter-fruit avocado whipped smooth with golden wildflower honey.", 20000, 7, true, 3, true, true},
		{"thick-shakes-smoothies", "Oreo Crunch Shake", "oreo-crunch-shake", "Crushed chocolate wafer cookies folded into a thick vanilla-cream shake.", 16500, 6, true, 4, true, true},

		// Desserts & Fruit Bowls
		{"desserts-fruit-bowls", "Caramel Custard Pudding", "caramel-custard-pudding", "Silky baked eggless vanilla custard glazed with amber caramel sauce.", 11000, 4, true, 1, false, true},
		{"desserts-fruit-bowls", "Classic Fruit Salad with Ice Cream", "classic-fruit-salad-ice-cream", "Chilled diced seasonal fruits topped with a generous scoop of vanilla ice cream.", 15000, 6, true, 2, false, true},
		{"desserts-fruit-bowls", "Exotic Tropical Fruit Bowl", "exotic-tropical-fruit-bowl", "Hand-cut kiwi, dragon fruit, mango, melon and pomegranate served chilled.", 16000, 6, true, 3, false, true},

		// Quick Bites
		{"quick-bites", "Paneer Tikka Grilled Sandwich", "paneer-tikka-grilled-sandwich", "Char-spiced paneer cubes, bell peppers and mint chutney grilled in sourdough.", 14000, 12, true, 1, false, false},
		{"quick-bites", "Classic Veg Club Sandwich", "classic-veg-club-sandwich", "Triple-decker toasted sandwich layered with crisp cucumber, tomato, slaw and cheese.", 13000, 10, true, 2, false, false},
		{"quick-bites", "Masala Cheese Toast", "masala-cheese-toast", "Golden toasted bread topped with spiced onion-pepper masala and melted cheddar.", 11000, 8, true, 3, false, false},
	}

	var existingItems int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM menu_items WHERE branch_id = $1`, branchID).Scan(&existingItems); err != nil {
		return fmt.Errorf("count menu items: %w", err)
	}
	if existingItems == 0 {
		for _, item := range items {
			var itemID int64
			err = tx.QueryRowContext(ctx, `
				INSERT INTO menu_items (
					organisation_id, branch_id, category_id, name, slug,
					description, price_paise, prep_time_minutes, is_veg,
					is_available, sort_order
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, TRUE, $10)
				ON CONFLICT (branch_id, slug) DO NOTHING
				RETURNING id
			`, orgID, branchID, catIDs[item.CategorySlug], item.Name, item.Slug, item.Description, item.PricePaise, item.PrepMinutes, item.IsVeg, item.SortOrder).Scan(&itemID)
			if err != nil {
				return fmt.Errorf("seed menu item %s: %w", item.Slug, err)
			}

			if item.AttachSweet {
				if _, err = tx.ExecContext(ctx, `
					INSERT INTO menu_item_modifier_groups (menu_item_id, modifier_group_id)
					VALUES ($1, $2) ON CONFLICT DO NOTHING
				`, itemID, sweetGroupID); err != nil {
					return fmt.Errorf("attach sweet group to %s: %w", item.Slug, err)
				}
			}
			if item.AttachAddon {
				if _, err = tx.ExecContext(ctx, `
					INSERT INTO menu_item_modifier_groups (menu_item_id, modifier_group_id)
					VALUES ($1, $2) ON CONFLICT DO NOTHING
				`, itemID, addonGroupID); err != nil {
					return fmt.Errorf("attach addon group to %s: %w", item.Slug, err)
				}
			}
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit seed tx: %w", err)
	}
	slog.Info("seed check complete", "organisationId", orgID, "branchId", branchID)
	return nil
}
