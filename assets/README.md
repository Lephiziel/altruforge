# Brand assets

Original Altruforge artwork, distributed under the repository's Apache-2.0 license.

| Files | Use |
| --- | --- |
| [Light header](hero-light.svg) and [dark header](hero-dark.svg) | A shared checkpoint illustrates the project's direction. The diagram does not measure concurrency. |
| [Light workflow](workflow-light.svg) and [dark workflow](workflow-dark.svg) | The successful path of one contribution in the current source preview. A run can stop before publication. |
| [Standalone mark](mark.svg) | The three paths and verification mark at icon size. |
| [Sharing artwork](social-preview.svg) and [PNG export](social-preview.png) | 1200 × 630 image for the repository's social preview. |

Keep both themes in sync. Use DejaVu Sans and DejaVu Sans Mono for the sharing artwork. From the repository root, render the PNG with Inkscape.

```sh
inkscape assets/social-preview.svg --export-filename=assets/social-preview.png --export-width=1200
```

Check legibility at typical README width. Keep essential information and links in plain text and include an accessible description with each image. The [repository settings](../docs/maintainer-setup.md) are separate from these files.
