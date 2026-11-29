# SFDockL – Logo

![SFDockL](sfdockl-logo.png)

## Idee

Das Logo setzt den Namen **SF**DL + **Dock**er + **L**oader direkt ins Bild:

| Element | Bedeutung |
|---|---|
| Orangener Pfeil nach unten | Der Download. Er taucht in den Container ein. |
| Türkiser Container | Der Docker-Container, in dem SFDockL läuft und in den die Dateien geladen werden. |
| Weißer Winkel | Das „L“ von Loader und zugleich das Dock, auf dem der Container steht. |

In der Wortmarke stehen die drei Namensteile in eigenen Farben: **SF** in Weiß, **Dock** in Türkis, **L** in Orange.

## Dateien

| Datei | Zweck |
|---|---|
| `sfdockl-icon.svg` | App-Icon, Vektor-Quelle (512 × 512, abgerundetes Quadrat) |
| `sfdockl-icon-512.png` | App-Icon als PNG, z. B. für Docker Hub, GitHub oder als PWA-Icon |
| `favicon.ico` | Favicon für die Web-Oberfläche (16, 32, 48 und 256 px) |
| `sfdockl-logo.svg` | Wortmarke mit Icon, Vektor-Quelle (1360 × 400) |
| `sfdockl-logo.png` | Wortmarke als PNG, z. B. für README und Login-Seite |

Die SVGs sind die Quellen. PNG und ICO werden daraus erzeugt.

## Farben

| Rolle | Hex |
|---|---|
| Hintergrund (Verlauf oben → unten) | `#16263F` → `#0B1524` |
| Container (Verlauf) | `#22D3C0` → `#0E8C9C` |
| Container-Rippen | `#0A6E7C` |
| Pfeil (Verlauf) | `#FFD27A` → `#FF9F2E` |
| Akzent Orange (Wortmarke „L“) | `#FFB547` |
| Hell (Dock, „SF“) | `#E8EEF6` |
| Untertitel | `#8A9BB3` |

Die Farben eignen sich als Grundpalette für eine dunkle Web-Oberfläche.

## Schrift

Wortmarke: **Inter Display ExtraBold** (800), Untertitel: **Inter Medium** (500). Beide stehen unter der SIL Open Font License.
Im SVG ist die Schrift nur referenziert, nicht in Pfade umgewandelt. Ohne installierte Inter-Schrift greift eine Ersatzschrift.

## Neu erzeugen

```bash
cd assets/logo
rsvg-convert -w 512  sfdockl-icon.svg -o sfdockl-icon-512.png
rsvg-convert -w 1360 sfdockl-logo.svg -o sfdockl-logo.png
for s in 16 32 48 256; do rsvg-convert -w $s sfdockl-icon.svg -o /tmp/i$s.png; done
convert /tmp/i16.png /tmp/i32.png /tmp/i48.png /tmp/i256.png favicon.ico
```

(`rsvg-convert` aus librsvg, `convert` aus ImageMagick)
