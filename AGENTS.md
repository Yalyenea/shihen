# Shihen project guidelines

Use English by default for public-facing content on GitHub. Keep `README.md` in English and link to the Simplified Chinese version in `README.zh-CN.md`. Keep the two guides in sync.

## Interface design

- Place charts, metrics, lists, details, and empty states directly on the page background. Avoid cards throughout the app.
- Establish hierarchy through spacing, alignment, type size, weight, and color. Avoid separate backgrounds, borders, shadows, rounded containers, and divider lines around sections, including on hover.
- Keep buttons, inputs, selections, and keyboard focus easy to recognize. When a chart and its details are linked, highlight the corresponding data point or row.
- Check reading order, alignment, and click targets in light and dark themes and in narrow windows whenever you add or change a view.

## Content and copy

- Show data, essential short labels, and actions by default. In both languages, omit standing explanations, calculation details, tutorials, and repeated headings. Give empty states one short message or one direct action.
- Reserve tooltips for useful details. Avoid moving removed instructions into tooltips. Explain the consequences of decisions such as granting permissions, clearing data, or overwriting files.
- Signal collection errors, missing permissions, and failed quota refreshes with the small red dot in the upper-right corner of the window. Show the cause on hover and open the relevant settings on click. Avoid duplicate error banners on Overview or other pages.

## AI usage

- Track local usage in the units the tools report. Never convert it to prices or collect, display, or export estimated costs. Show actual balances, limits, and bills reported by providers separately on the Accounts page.
- Keep current readings for every quota period. Plot remaining quota only for seven-day periods. Hide the trend when weekly data is unavailable.

## Memory and storage

- Derive storage needs from the date ranges, calculations, and chart resolution the UI supports. Retain only the data needed for display and accurate totals. Avoid keeping duplicate readings from every log entry indefinitely. For Codex and similar tools, preserve each quota period’s current value, necessary start and end readings, and the boundaries of resets and gaps.
- Give frequently sampled history an explicit size threshold. Once it reaches that threshold, compact it automatically in batches, oldest first. At 1 MiB of quota history, keep raw readings for the last 48 hours. For older data, retain the first and last readings in each half hour and the readings on either side of a reset.
- Compare displayed values, trends, and details before and after compaction over identical ranges. Include custom ranges and ranges that span quota periods.
- Query and render on demand, bound caches and queues, and release idle resources when a view closes. Measure memory separately in the background, in Quick View, and in the main window. Account for database files, temporary journals, and backups separately.

## Development

- Build and test the mobile app on `hp` through Rex. The test phone is connected to `hp`.
