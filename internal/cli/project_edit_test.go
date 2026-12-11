package cli

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestProjectCreateAllFields(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/customers" {
			fmt.Fprint(w, `[{"id":7,"name":"Acme"}]`)
			return
		}
		expectWrite(t, r, "POST", "/projects", `{"name":"Atlas","customer":7,"number":"P1","comment":"Migration","invoiceText":"Prestation","orderNumber":"BC8","color":"#3388AA","orderDate":"2027-01-01","start":"2027-01-01","end":"2027-01-01","lockedUntil":"2026-12-31","visible":false,"billable":true,"globalActivities":false,"budget":"1250.50","budgetType":"month","timeBudget":"40:30:00","teams":[2,6]}`)
		fmt.Fprint(w, `{"id":55,"name":"Atlas","customer":{"id":7,"name":"Acme"},"number":"P1","comment":"Migration","invoiceText":"Prestation","orderNumber":"BC8","color":"#3388AA","orderDate":"2027-01-01","start":"2027-01-01","end":"2027-01-01","lockedUntil":"2026-12-31","visible":false,"billable":true,"globalActivities":false,"budget":1250.5,"budgetType":"month","timeBudget":145800,"teams":[{"id":6},{"id":2}]}`)
	})
	data := readData[map[string]any](t, runReadCLI(t, tr, false, "project", "create", "Atlas", "--client", "Acme", "--number", "P1",
		"--description", "Migration", "--invoice-text", "Prestation", "--order-number", "BC8", "--color", "#3388AA",
		"--order-date", "2027-01-01", "--start", "2027-01-01", "--end", "2027-01-01", "--locked-until", "2026-12-31",
		"--visible=false", "--billable", "--global-activities=false", "--budget", "1250.50", "--budget-type", "month", "--time-budget", "40h30",
		"--team", "6", "--team", "2"))
	if data["id"] != float64(55) || data["visible"] != false {
		t.Fatalf("unexpected project: %v", data)
	}
}

func TestProjectCreateMinimal(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "POST", "/projects", `{"name":"Atlas","customer":7}`)
		fmt.Fprint(w, `{"id":55,"name":"Atlas","customer":7,"visible":true}`)
	})
	result := runReadCLI(t, tr, false, "project", "create", "Atlas", "--client", "7", "--plain")
	if result.exit != 0 || !strings.Contains(result.stdout, "#55") || !strings.Contains(result.stdout, "Atlas") {
		t.Fatalf("unexpected text: %+v", result)
	}
}

func TestProjectEditPartialAndClear(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "PATCH", "/projects/42", `{"end":null,"orderDate":null,"lockedUntil":null,"budgetType":null,"timeBudget":"0:00:00","visible":false,"billable":false}`)
		fmt.Fprint(w, `{"id":42,"name":"Atlas","start":"2026-12-01","end":null,"orderDate":null,"lockedUntil":null,"budgetType":null,"timeBudget":0,"visible":false,"billable":false}`)
	})
	data := readData[map[string]any](t, runReadCLI(t, tr, false, "project", "edit", "42", "--clear-end", "--clear-order-date", "--clear-locked-until", "--budget-type", "all", "--time-budget", "0", "--visible=false", "--billable=false"))
	if data["start"] != "2026-12-01" {
		t.Fatal(data)
	}
}

func TestProjectEditSingleDate(t *testing.T) {
	for _, test := range []struct{ name, date, code string }{
		{"last day matches first", "2027-03-20", ""},
		{"server rejects range", "2027-03-19", "validation"},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := 0
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				expectWrite(t, r, "PATCH", "/projects/42", fmt.Sprintf(`{"end":"%sT00:00:00"}`, test.date))
				if test.code == "validation" {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"message":"Validation Failed","errors":{"children":{"end":{"errors":["End must not precede start"]}}}}`)
					return
				}
				fmt.Fprint(w, `{"id":42,"name":"Atlas","start":"2027-03-20","end":"2027-03-20T23:59:59-11:00"}`)
			})
			runReadCLI(t, tr, false, "project", "edit", "42", "--end", test.date).envelope(t, test.code)
			if requests != 1 {
				t.Fatalf("expected a single partial PATCH, got %d project requests", requests)
			}
		})
	}
}

func TestProjectEditRejectsInvalidInputs(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
	})
	for _, flags := range [][]string{
		{}, {"--clear-end", "--end", "2027-02-01"}, {"--start", "2027-02-29"},
		{"--start", "2027-02-03", "--end", "2027-02-01"}, {"--time-budget", "-1h"}, {"--budget", "-1"}, {"--budget-type", "week"},
	} {
		runReadCLI(t, tr, false, append([]string{"project", "edit", "42"}, flags...)...).envelope(t, "usage")
	}
}

func TestProjectEditRejectsUnconfirmedFields(t *testing.T) {
	for _, test := range []struct{ field, reply, code string }{
		{"--visible=false", `{"id":42,"visible":true}`, "write_mismatch"},
		{"--visible=false", `{"id":43,"visible":false}`, "write_unconfirmed"},
		{"--clear-start", `{"id":42}`, "write_mismatch"},
	} {
		tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, test.reply)
		})
		runReadCLI(t, tr, false, "project", "edit", "42", test.field).envelope(t, test.code)
	}
}

func TestProjectEditInvoiceLabelUnavailable(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "PATCH", "/projects/42", `{"invoiceText":"Prestation"}`)
		fmt.Fprint(w, `{"id":42,"name":"Atlas"}`)
	})
	data := readData[map[string]any](t, runReadCLI(t, tr, false, "project", "edit", "42", "--invoice-text", "Prestation"))
	if _, fabricated := data["invoiceText"]; fabricated || data["warning"] == nil {
		t.Fatalf("want warning for an unreadable invoice label: %+v", data)
	}
	s := runReadCLI(t, tr, false, "project", "edit", "42", "--invoice-text", "Prestation", "--plain")
	if !strings.Contains(s.stdout, "vérifier le libellé de facture") {
		t.Fatal(s)
	}
}

func TestProjectEditPlainBudgetAndVisibility(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "PATCH", "/projects/42", `{"timeBudget":"80:00:00","budget":"88","budgetType":"month","visible":false,"customer":7}`)
		fmt.Fprint(w, `{"id":42,"name":"Atlas","customer":7,"parentTitle":"Acme","timeBudget":288000,"budget":"88.00","budgetType":"month","visible":false}`)
	})
	result := runReadCLI(t, tr, false, "project", "edit", "42", "--client", "7", "--time-budget", "80h", "--budget", "0088", "--budget-type", "month", "--visible=false", "--plain")
	for _, fragment := range []string{"#42", "Client  #7  Acme", "Budget temps  80h00", "Périodicité  mensuelle", "88.00", "Visible  non"} {
		if result.exit != 0 || !strings.Contains(result.stdout, fragment) {
			t.Fatalf("want %q in %+v", fragment, result)
		}
	}
}
