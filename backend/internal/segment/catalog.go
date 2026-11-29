package segment

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
)

// FieldInfo describes one whitelisted field for the catalog: the prompt lists it, and
// the UI shows it when a brief asks for something the whitelist cannot express
// (FR-AUD-05, GET /api/segment/catalog).
type FieldInfo struct {
	Field       Field  `json:"field"`
	Label       string `json:"label"`
	Ops         []Op   `json:"ops"`
	Description string `json:"description"`
}

// FieldCatalog is the whitelist in catalog order, with a Turkish label and description.
func FieldCatalog() []FieldInfo {
	window := "son " + strconv.Itoa(MinWithinDays) + "-" + strconv.Itoa(MaxWithinDays) + " gün içinde"
	counts := "En az N kez (" + strconv.Itoa(MinCount) + "-" + strconv.Itoa(MaxCount) + ") ya da hiç, " + window
	return []FieldInfo{
		{FieldCity, "Şehir", opNames(whitelist[FieldCity]), "Bir şehir ya da en fazla " + strconv.Itoa(MaxCities) + " şehirden biri"},
		{FieldAge, "Yaş", opNames(whitelist[FieldAge]), strconv.Itoa(MinAge) + "-" + strconv.Itoa(MaxAge) + " arası; en az, en çok ya da arasında"},
		{FieldCartAdd, "Sepete ekleme", opNames(eventOps), counts},
		{FieldPurchase, "Satın alma", opNames(eventOps), counts},
		{FieldProductView, "Ürün görüntüleme", opNames(eventOps), counts},
	}
}

// LoadCatalog reads the canonical city names (A-10).
func LoadCatalog(ctx context.Context, pool *pgxpool.Pool) (Catalog, error) {
	rows, err := pool.Query(ctx, "SELECT name FROM cities ORDER BY name")
	if err != nil {
		return Catalog{}, fmt.Errorf("reading the cities: %w", err)
	}
	defer rows.Close()
	cat := Catalog{Cities: []string{}}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return Catalog{}, fmt.Errorf("reading the cities: %w", err)
		}
		cat.Cities = append(cat.Cities, name)
	}
	if err := rows.Err(); err != nil {
		return Catalog{}, fmt.Errorf("reading the cities: %w", err)
	}
	return cat, nil
}
