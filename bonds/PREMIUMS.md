# Does interest coverage help explain Russian bond spreads?

**The cutoff changes the result.** With a ₽3bn revenue split, the revenue-only estimate had lower mean absolute error than the raw interest coverage table on six of seven December dates and the pooled table on five. At ₽5bn the raw coverage table beat revenue alone on six dates. Even the best of the three methods at the original split missed by 1,420 bp on average on 16 December. Use the gaps to investigate issuers. This sample cannot support precise credit ratings or fair yields.

## What the CLI estimates

The starting idea comes from [Damodaran's synthetic rating method](https://pages.stern.nyu.edu/~adamodar/New_Home_Page/valquestions/syntrating.htm). Here the size measure is annual standalone РСБУ revenue. Coverage is profit from sales divided by absolute interest expense. The observed outcome is the spread over the duration-matched OFZ curve. It includes liquidity, credit and other effects. The estimates use local observations directly, without importing US ratings or default spreads.

Each eligible ИНН contributes its highest-turnover qualifying issue once per day. The [market rules](README.md#market-spreads) define the filters and source limitations.

| Method | Calculation |
| --- | --- |
| Size only | Median spread of all selected issuers in the same revenue band. |
| Raw ICR | Median spread of the same revenue and interest coverage band. P25 and P75 use linear interpolation at ranks `(n−1) × p` from zero. |
| Pooled ICR | Assume spreads should be flat or fall as coverage rises within a revenue band. If a stronger band has a higher median, combine the two neighboring supported bands and recompute the median from all individual issuers. Repeat until the order holds. |

The pooling assumption is experimental. Both the original medians and the contributing bands remain visible. A band with fewer than five observations by default contributes nothing to the pooled fit and gets no fitted estimate. Its observations still count for the size-only comparison. Changing `-min-peers` changes the support rule.

The summary table includes everyone selected. For each issuer comparison, remove the entire target ИНН **before** counting peers, computing medians and pooling. This can change which bands combine. The peer yield equals the issue's OFZ rate plus the fitted premium divided by 100, in annual percent. Both gap columns subtract the corresponding peer spread from the observed spread in basis points.

### One issuer, 16 December

СтанкоМашСтрой (5835103100) had 1.08× coverage. RU000A10D3R8 had an observed spread of 5,416.89 bp. Without that issuer, the ten remaining 1–2× peers below ₽3bn had a median of 4,059.695 bp, low enough for this band to stand on its own. The resulting gap was +1,357.195 bp. All 31 other issuers below ₽3bn had a median of 3,012.85 bp, giving a size-only gap of +2,404.04 bp. The estimate depends heavily on the peer definition.

## Why the raw medians reverse

**Below ₽3bn, the middle of the sample is unstable.** On 16 December the eight names below 1× had a median of 4,231 bp, compared with 4,758 bp for the eleven names at 1–2×. The two middle observations in the first band were Эфферон at 2,860 bp and Органик Парк at 5,601 bp. Removing either shifts the median to the other. That range exceeds the 527 bp difference between the raw medians. Pooling gives 4,758 bp for the combined 19 names. The 13 names at 2× or above remain at 1,759 bp.

**Above the cut, the groups contain very different sized issuers.** Median revenue was ₽16.05bn in the 1–2× band and ₽5.39bn in the 2× and above band. Four of the 13 names at 1–2× exceeded ₽100bn in revenue, including ВсеИнструменты.ру, ПГК and ВымпелКом at 168, 175 and 206 bp. Only one of the 12 names at 2× or above exceeded ₽100bn.

| Revenue on 16 December | ICR below 1× | 1× to below 2× | 2× and above |
| --- | ---: | ---: | ---: |
| ₽3bn and above | 17 / 660 | 13 / 405 | 12 / 733 |
| ₽3bn to below ₽100bn | 13 / 1,080 | 9 / 1,757 | 11 / 785 |
| ₽100bn and above | 4 / 118 | 4 / 191 | 1 / 170 |

Cells show issuer count / raw median bp. Separating the nine largest names reverses the ordering of the middle and strongest bands. It leaves too few peers to fit any of the largest group's three coverage bands. This sensitivity check helps explain the original result. It does not establish a causal effect or an optimal cutoff. With the original cut the pooled fit combines all 42 larger issuers at 671 bp.

## Seven daily checks

For each date, compare the held-out spread with each method's estimate and average the absolute differences. All methods use the same issuers for which the coverage estimate is available after exclusion. Lower errors are better. These are same-day comparisons with substantial overlap across dates. They do not test future defaults or returns.

| December 2026, MSK | Tested / selected | Size only, bp | Raw ICR, bp | Pooled ICR, bp |
| --- | ---: | ---: | ---: | ---: |
| [7, 16:15](https://github.com/rudnitskiyds-prog/invest-analytics/commit/6a54db3b2af6a597a8a8977365bfe1c96d3178a5) | 75 / 75 | 1,627 | 1,653 | 1,628 |
| [8, 17:23](https://github.com/rudnitskiyds-prog/invest-analytics/commit/b6ba2eaa97f31e256b7d27d3469f7e128414d61f) | 73 / 73 | 1,637 | 1,661 | 1,677 |
| [9, 19:39](https://github.com/rudnitskiyds-prog/invest-analytics/commit/5addc39acc3504ad140973c3c4c484c67f94bf71) | 71 / 71 | 1,779 | 1,817 | 1,786 |
| [10, 21:09](https://github.com/rudnitskiyds-prog/invest-analytics/commit/ccfdf5835d5ebf1b21271ea63234f9431d56fb00) | 73 / 73 | 1,651 | 1,573 | 1,560 |
| [11, 22:34](https://github.com/rudnitskiyds-prog/invest-analytics/commit/a0150741112e4b0badc65a859c06d7fce3d5e130) | 71 / 71 | 1,598 | 1,610 | 1,520 |
| [14, 22:08](https://github.com/rudnitskiyds-prog/invest-analytics/commit/abf9eedb3ad2876277a282d9dd89a6cdef483abe) | 70 / 70 | 1,427 | 1,559 | 1,502 |
| [16, 17:24](https://github.com/rudnitskiyds-prog/invest-analytics/commit/4eefb0fc0c73f01af56d68b861fcc0df593b04d6) | 74 / 74 | 1,420 | 1,592 | 1,499 |

Changing only the revenue cut kept all 507 issuer-date comparisons. The table below gives each date equal weight.

| Revenue cut | Size only, bp | Raw ICR, bp | Pooled ICR, bp |
| --- | ---: | ---: | ---: |
| ₽3bn | 1,591 | 1,638 | 1,596 |
| ₽5bn | 1,669 | 1,574 | 1,630 |

The best results at these two cuts differ by only 18 bp on unrounded numbers. We explored several splits on these same dates, so a new sample would be needed to justify changing the default. A ₽100,000 turnover threshold at the original split left 67 comparable issuers on 16 December. Errors were 1,332, 1,469 and 1,391 bp respectively. Check the denominators before comparing filters or size cuts.

These observations combine third-party intraday quotes with the [same day's official OFZ curve](https://www.cbr.ru/hd_base/zcyc_params/). Direct ISS history returned HTTP 503 in this environment. All seven archived collector versions filter out yields below −10% and above 100%. This can hide distressed issuers. Of 27 preliminary names below ₽3bn with coverage under 1×, only eight contributed on 16 December.

For 1, 2 and 15 December the archive returned an older date. The 3 December snapshot was overnight. The [4 December collector](https://github.com/rudnitskiyds-prog/invest-analytics/blob/7e98f397dde92f94de6fa8b6d56efe342f0deb73/scripts/collect_data.py) lacked the later yield filter and its 07:19 MSK snapshot had only 35 selected issuers. We kept it outside the seven comparable dates. The CLI applies no extra high-yield ceiling.

### Reproduce from the repository root

```sh
for d in 07 08 09 10 11 14 16
do
    file="var/bonds/2026-12-$d.json"
    if [ ! -f "$file" ]; then
        go run ./bonds -market "mirror:2026-12-$d" -save-market "$file" || exit 1
    fi
    go run ./bonds -market "$file" -premiums || exit 1
    go run ./bonds -market "$file" -premiums -sizes 5 || exit 1
done

go run ./bonds -market var/bonds/2026-12-16.json -premiums -sizes 3,100
go run ./bonds -market var/bonds/2026-12-16.json -premiums -min-turnover 100000
go run ./bonds -market var/bonds/2026-12-16.json -premiums -inn 5835103100
```
