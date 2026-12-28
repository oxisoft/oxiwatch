# Image assets

| File | Used by | Size | Status |
|------|---------|------|--------|
| `banner.png` | README header | 1280×320 | ✅ generated |
| `og.png` | Social preview (GitHub + landing page OG/Twitter card) | 1280×640 | ✅ generated |
| `favicon.png` | Landing page favicon | 256×256 | ✅ generated |
| `matrix-alert.png` | README + landing-page screenshot | 800×1376 | ✅ real capture (2026-12-28) |

The generated images are vector-sourced from `_src/*.svg`. Edit the SVG and re-run the
render command below to regenerate.

## The screenshot: `matrix-alert.png`

- **What it shows:** a daily failed-attempt report and an SSH login alert as Element renders
  them in a Matrix room, both sent by OxiWatch's own notifier and report code over the Matrix
  client-server API (to a throwaway local homeserver).
- **Real data:** the report is generated from a production server's database for one real day
  (attacker usernames and IPs are real). The server name and IP (`web-01`, `203.0.113.10`) and the
  login alert's user, IP and place are placeholders (documentation IP ranges), so no private
  hostname, account or own address is published.
- **Replacing it:** keep it 420-800 px wide, redact server names, usernames and your own IPs,
  update the `<img>` in `README.md` and `docs/index.html` (alt text, width/height) together.

## Regenerating the brand images

```bash
cd docs/assets
rsvg-convert -w 1280 -h 320 _src/banner.svg  -o banner.png
rsvg-convert -w 1280 -h 640 _src/og.svg      -o og.png
rsvg-convert -w 256  -h 256 _src/favicon.svg -o favicon.png
```

## Don't forget
After everything's pushed, upload `og.png` under GitHub repo
**Settings → General → Social preview** so shared links show the card.
