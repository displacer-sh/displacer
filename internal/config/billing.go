package config

import (
	"fmt"
	"net/url"
	"strings"
)

// Billing is how a hosted control plane's web app charges teams, through
// Stripe. With no StripeSecret it uses a fake provider that serves its
// own checkout and portal pages, for running the web app locally.
type Billing struct {
	// StripeSecret is the Stripe API secret key (sk_live_… or sk_test_…).
	StripeSecret string `env:"DISPLACER_STRIPE_SECRET"`
	// StripeWebhookSecret checks the signatures on Stripe's webhook
	// (whsec_…); required with StripeSecret.
	StripeWebhookSecret string `env:"DISPLACER_STRIPE_WEBHOOK_SECRET"`
	// StripePriceTeam is the Team plan's per-seat monthly price (price_…);
	// required with StripeSecret.
	StripePriceTeam string `env:"DISPLACER_STRIPE_PRICE_TEAM"`
	// StripePublishableKey is the publishable key (pk_live_… or
	// pk_test_…) the billing page's Stripe.js takes cards with; required
	// with StripeSecret unless StripeAPI is set, when the page uses its
	// own stand-in card fields.
	StripePublishableKey string `env:"DISPLACER_STRIPE_PUBLISHABLE_KEY"`
	// StripeAPI overrides Stripe's API base URL, for stripe-mock
	// (http://127.0.0.1:12111). Empty is Stripe's own API. With an
	// override, checkout hands off to the app's own stand-in page and the
	// billing page takes cards with its own stand-in fields.
	StripeAPI string `env:"DISPLACER_STRIPE_API"`
}

// validateBilling checks that a Stripe secret comes with what it needs.
func (c Config) validateBilling(p *problems) {
	b := c.Billing
	if b.StripeSecret == "" {
		return
	}
	if !strings.HasPrefix(b.StripeSecret, "sk_") && !strings.HasPrefix(b.StripeSecret, "rk_") {
		p.bad("DISPLACER_STRIPE_SECRET", "want a Stripe secret or restricted key, sk_… or rk_…")
	}
	if b.StripeWebhookSecret == "" {
		p.bad("DISPLACER_STRIPE_WEBHOOK_SECRET", "is required with DISPLACER_STRIPE_SECRET")
	}
	if b.StripePriceTeam == "" {
		p.bad("DISPLACER_STRIPE_PRICE_TEAM", "is required with DISPLACER_STRIPE_SECRET")
	}
	if k := b.StripePublishableKey; k != "" && !strings.HasPrefix(k, "pk_") {
		p.bad("DISPLACER_STRIPE_PUBLISHABLE_KEY", "want a Stripe publishable key, pk_…")
	} else if k == "" && b.StripeAPI == "" {
		p.bad("DISPLACER_STRIPE_PUBLISHABLE_KEY", "is required with DISPLACER_STRIPE_SECRET")
	}
	if a := b.StripeAPI; a != "" {
		if u, err := url.Parse(a); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			p.bad("DISPLACER_STRIPE_API", fmt.Sprintf("%q: want a base URL, like http://127.0.0.1:12111", a))
		}
	}
}
