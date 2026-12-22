### Input

![input.png](input.png)

### Output (Expand to see)

<details>

<summary>(before you click, I have to warn you against the flashing lights)</summary>

![output.gif](output.gif)

</details>


### Installation

```bash
go install github.com/egeozcan/gifDisco@latest
```

### Usage

```bash
# Basic usage (reads input.png, outputs {timestamp}_disco.gif)
gifDisco

# Specify input and output
gifDisco -input photo.jpg -output my_disco

# Pipe input
cat image.png | gifDisco
```

### Output Formats

Choose your poison with `-format`:

| Format | Flag | Description |
|--------|------|-------------|
| GIF | `-format gif` | Classic animated GIF (default) |
| WebP | `-format webp` | ~30-50% smaller than GIF |
| MP4 | `-format mp4` | H.264 video, plays almost everywhere |
| PNG | `-format png` | Lossless PNG sequence (folder) |

```bash
# Efficient WebP output
gifDisco -input photo.jpg -format webp

# Video output
gifDisco -input photo.jpg -format mp4 -output party

# PNG sequence for editing
gifDisco -format png -output frames
```

**Note:** WebP requires [ffmpeg](https://ffmpeg.org/) to be installed. If it's not found, falls back to GIF. MP4 needs nothing: the H.264 encoder is built in.

MP4 video needs even dimensions, so images with an odd width or height come out one pixel larger.

### Have Mercy On My Eyes

Look, we get it. Not everyone wants to feel like they're staring directly into a 90s rave. If you value your retinas (or just want to share your creation without triggering your coworkers), use the `-mercy` flag:

```bash
gifDisco -mercy -input photo.jpg
```

This enables "gentle disco" mode:
- No seizure-inducing color inversions
- Soft, harmonious colors that flow like a calm river of pastels
- No flashy light cones attacking your eyeballs
- Fewer fills for a subtler effect

It's still disco, just... disco for people who drink herbal tea.

### Flags

| Flag | Description |
|------|-------------|
| `-input` | Input image file (default: input.png or stdin) |
| `-output` | Output filename without extension (use `-` for stdout) |
| `-format` | Output format: gif, webp, mp4, or png |
| `-mercy` | Spare your eyes from the full disco assault |

### Piping Like a Plumber

Why stop at files? Chain your disco madness with other tools using `-output -`:

```bash
# Pipe to another program
gifDisco -input photo.jpg -output - | some_image_tool

# Full pipeline: input AND output piped
cat photo.jpg | gifDisco -output - | curl -X POST -d @- https://example.com/upload

# Because why not
gifDisco -input cat.png -format webp -output - | ffplay -
```

Works with GIF, WebP, and MP4. PNG sequence can't be piped (it's multiple files, we're not magicians).

### Smart Output Naming

When using the default output name (no `-output` flag), existing files won't be overwritten. Instead, `_1`, `_2`, etc. are appended:

```
20260124120000_disco.gif
20260124120000_disco_1.gif
20260124120000_disco_2.gif
```

### TODO

- [X] Nothing. It's perfect.
- [X] OK fine, added more output formats.
- [X] And input/output file naming. Happy now?
- [X] Added mercy mode for the faint of heart.
- [X] Piping support, because someone wanted to live in the terminal.

### Adopt a Panda

If you like this project (for some inexplicable reason),
you can adopt a panda from [WWF](https://gifts.worldwildlife.org/gift-center/gifts/Species-Adoptions/Panda),
or you can become a panda, which has the added benefit of being able to adopt yourself.
