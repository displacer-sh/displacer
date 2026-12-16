package controller

import (
	"slices"
	"testing"
)

func TestHomeCost_ServicesOnAServer_CountsThemAndTheirLimits(t *testing.T) {
	t.Parallel()
	c, _, _ := awaySetup(t)
	c.proj.Services["db"].Memory = 1 << 30
	c.proj.Services["api"].Memory = 0

	got := c.HomeCost()

	if !slices.Equal(got.Services, []string{"api", "db"}) || got.Memory != 1<<30 || got.Unlimited != 1 {
		t.Fatalf("cost = %+v", got)
	}
	c.placement["api"] = "laptop"
	if got := c.HomeCost(); !slices.Equal(got.Services, []string{"db"}) || got.Unlimited != 0 {
		t.Fatalf("with api here, cost = %+v", got)
	}
}
