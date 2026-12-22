package cli

// `one-shots capture`: collect a held (manual capture) one-shot payment.
// Kept out of checkout.go, which is near the file-size limit and is read by
// path from an API test for its method list.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/billkit-eu/billkit-cli/internal/api"
	"github.com/spf13/cobra"
)

// captureModes mirrors the API's `capture_mode` literal on
// OneShotPaymentCreate. "manual" holds the money on the payer's card or
// PayPal account until it is captured or released; the server decides which
// methods can hold one, so only the vocabulary is checked here.
var captureModes = []string{"automatic", "manual"}

func oneShotsCaptureCmd(g *globals) *cobra.Command {
	var (
		amount  int64
		idemKey string
	)
	cmd := &cobra.Command{
		Use:   "capture <one-shot-id>",
		Short: "Collect a one-shot payment created with --capture-mode manual",
		Long: "Capture the money a manual-capture one-shot payment holds, and print the\n" +
			"payment. Without --amount the whole authorized amount is collected:\n\n" +
			"  billkit one-shots capture osp_123\n\n" +
			"--amount collects less, in minor units, and the rest of the hold is\n" +
			"released:\n\n" +
			"  billkit one-shots capture osp_123 --amount 1500\n\n" +
			"A one-shot is captured once. Repeating the same capture prints the\n" +
			"payment again without capturing twice; a different amount after a\n" +
			"capture is 409 state_conflict.\n" +
			"The payment turns paid when Mollie confirms the capture, usually within\n" +
			"seconds; until then it is printed as authorized. Release a hold you will\n" +
			"not collect with `billkit one-shots cancel` instead.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			partial := cmd.Flags().Changed("amount")
			if partial && amount <= 0 {
				return usageErrorf("--amount must be a positive whole number of minor units (cents for EUR), got %d", amount)
			}
			call := mutatingCall{
				method:   "POST",
				path:     "/v1/checkout/one_shot/" + url.PathEscape(id) + "/capture",
				moves:    true,
				what:     describeCapture(id, amount, partial, ""),
				checkCmd: "billkit one-shots retrieve " + shellQuote(id),
				idemKey:  idemKey,
			}
			if partial {
				// A nil body sends none, which the API reads as "capture it
				// all"; an explicit amount is the only reason to send one.
				call.body = map[string]any{"amount_cents": amount}
				call.describe = func(ctx context.Context, c *api.Client) string {
					return describeCapture(id, amount, true, oneShotCurrency(ctx, c, id))
				}
			}
			out, err := runMutating(cmd, g, call)
			if err != nil {
				return err
			}
			fprintJSON(cmd.OutOrStdout(), g.color, out)
			return nil
		},
	}
	cmd.Flags().Int64Var(&amount, "amount", 0, "capture only this much, in the currency's minor units (default: the whole authorized amount)")
	cmd.Flags().StringVar(&idemKey, "idempotency-key", "", "Idempotency-Key for safe retries")
	return cmd
}

// describeCapture names the capture in one clause for the confirmation
// banner. Like describeRefund, a partial amount whose currency could not be
// read is shown in minor units rather than formatted with a guessed exponent.
func describeCapture(id string, amount int64, partial bool, currency string) string {
	if !partial {
		return "capture the full authorized amount of one-shot payment " + id
	}
	return fmt.Sprintf("capture %s of one-shot payment %s", formatMoney(amount, currency), id)
}

// oneShotCurrency reads a one-shot's currency for the banner. Best effort:
// any failure returns "" and the amount stays in minor units.
func oneShotCurrency(ctx context.Context, c *api.Client, id string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := c.Do(ctx, "GET", "/v1/checkout/one_shot/"+url.PathEscape(id), nil)
	if err != nil {
		return ""
	}
	var obj struct {
		Currency string `json:"currency"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	return obj.Currency
}
