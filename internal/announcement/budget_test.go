package announcement

import "testing"

func TestBudgetFloorValue(t *testing.T) {
	cases := map[string]int{
		"":           0,
		"100 元":      100,
		"100-2000 元": 100,
		"100-200 元；赠品：餐食（价值 500 元）": 100,
		"1 元；赠品：海鲜双人餐（价值 299 元）":    1,
		"佣金 10%":        0,
		"佣金 10%；500 元":  500,
		"1w-2w":         10000,
		"3k":            3000,
		"1,000-2,500 元": 1000,
		"10-1000 元；赠品：益生菌样装（价值 50 元）": 10,
		"佣金 10% + 500 元": 500,
	}
	for budget, want := range cases {
		if got := budgetFloorValue(budget); got != want {
			t.Errorf("budgetFloorValue(%q) = %d, want %d", budget, got, want)
		}
	}
}
