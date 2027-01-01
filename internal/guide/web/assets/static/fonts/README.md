# Fonts of the guide website

Latin subsets of two variable fonts, upright, with the weights 400 to 700. Both are under the SIL Open Font
License 1.1, without a reserved font name.

| File | Made from | SHA-256 |
| --- | --- | --- |
| `inter-latin.woff2` | Inter 4.1, `InterVariable.ttf` | `464016eff5433742379e713b41664752e880373b5ef8630170adecc8e0da6492` |
| `jetbrains-mono-latin.woff2` | JetBrains Mono 2.304, `fonts/variable/JetBrainsMono[wght].ttf` | `ab377b49f97b51915056025c8ef63ed7b7259aa05086c55dc4c60890dd1da793` |

The sources. Their projects publish no checksums, so these are of the files downloaded on 2027-01-01:

- <https://github.com/rsms/inter/releases/download/v4.1/Inter-4.1.zip>
  `9883fdd4a49d4fb66bd8177ba6625ef9a64aa45899767dde3d36aa425756b11e`,
  its `InterVariable.ttf` `4989b125924991b90d05b2d16e0e388c48f7d5bb8b30539bbf9c755278d0ccaf`,
  its `LICENSE.txt` is `inter-OFL.txt`
- <https://github.com/JetBrains/JetBrainsMono/releases/download/v2.304/JetBrainsMono-2.304.zip>
  `6f6376c6ed2960ea8a963cd7387ec9d76e3f629125bc33d1fdcd7eb7012f7bbf`,
  its `JetBrainsMono[wght].ttf` `662a196d58f1183bf2d77428b6d5283fe3f45161ab021bea4036bc98e5cac016`,
  its `OFL.txt` is `jetbrains-mono-OFL.txt`

Made with Python 3.13, fonttools 4.60.1 and brotli 1.1.0. The same commands give the same bytes:

```sh
latin=U+0020-007E,U+00A0-00FF,U+0131,U+0152-0153,U+02C6,U+02DA,U+02DC,U+2013-2014,U+2018-201A,U+201C-201E,U+2020-2022,U+2026,U+2030,U+2039-203A,U+2044,U+20AC,U+2122,U+2190-2193,U+2212,U+2318,U+2713
options="--layout-features=ccmp,locl,mark,mkmk,kern,tnum --flavor=woff2 --name-IDs=0,1,2,3,4,5,6,13,14"

fonttools varLib.instancer InterVariable.ttf opsz=14 wght=400:700 --no-recalc-timestamp -o inter.ttf
pyftsubset inter.ttf --unicodes="$latin" $options --output-file=inter-latin.woff2

fonttools varLib.instancer 'JetBrainsMono[wght].ttf' wght=400:700 --no-recalc-timestamp -o mono.ttf
pyftsubset mono.ttf --unicodes="$latin,U+2500-257F,U+26A1,U+279C" $options --output-file=jetbrains-mono-latin.woff2
```

The feature `calt` is left out on purpose: it would draw `->` and other code as one sign.
