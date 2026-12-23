# Invoiced by Month report API

Read-only. `GET /api/v1/reports/invoiced-by-month`. The response (errors included) is JSON and carries
`Cache-Control: no-store` and an `X-Request-ID` header. Money is a decimal string with two places (`"148.56"`).

Twelve monthly totals of invoices for one year: the billed counterpart of the Revenue grid in
[sales-breakdown](sales-breakdown.md), which counts payments collected. It exists for dashboards that chart what was
invoiced per month.

**What counts.** The same invoices as [Total Sales](total-sales.md): invoices that are **sent, partly paid or paid** and not
deleted, each at its total, in the month of its **invoice date**. The twelve months add up to the year's Total Sales
amount.

## Query parameters

Anything not listed here is rejected with a 422, like the other reports.

| Parameter | Type | Meaning | Default |
|---|---|---|---|
| `year` | int, 2000 to 2100 | The calendar year | the current year |

## Response

```json
{
  "year": 2026,
  "months": ["0.00","0.00","0.00","0.00","0.00","0.00","0.00","0.00","10.00","861.06","0.00","0.00"],
  "total": "871.06",
  "tax_months": ["0.00","0.00","0.00","0.00","0.00","0.00","0.00","0.00","0.00","1.04","0.00","0.00"],
  "tax": "1.04"
}
```

`months` and `tax_months` always have twelve entries, January first. The totals include sales tax; `tax_months` and `tax`
say how much. An invalid `year` is a 422 `invalid_input` on the `year` field.
