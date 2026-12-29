`NotoSerifTC-subset.woff2` 是 [Noto Serif TC](https://github.com/google/fonts/tree/main/ofl/notoseriftc) Bold 的子集，
只含 `glyphs.txt` 裡的字（標題、物品名稱與數字），授權為 SIL Open Font License 1.1（`OFL.txt`）。
沒收錄的字會改用一般內文字體，不會變成方框。要增加字時，把字加進 `glyphs.txt` 後重新產生：

```bash
pip install fonttools brotli
fonttools varLib.instancer 'NotoSerifTC[wght].ttf' wght=700 -o bold.ttf
pyftsubset bold.ttf --text-file=glyphs.txt --flavor=woff2 --layout-features=tnum,kern --output-file=NotoSerifTC-subset.woff2
```
