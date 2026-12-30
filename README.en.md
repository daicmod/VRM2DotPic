# VRM2DotPic

[日本語](README.md) | **English**

**A free Windows tool that turns VRM 3D avatars into pixel-art animations: walking, running, waving and more.**

Open a VRM file, press a button, and you get pixel-art sprite sheets ready for your game. You can also edit the avatar's expression, pose, body shape and colors.

![Pixel art walking in 8 directions](docs/images/walk-8dir.gif)

- **Easy**: nothing to install. Drop a VRM and export
- **7 built-in motions**: walk, run, jump, wave, idle, bow and cheer. Motion files (`.vrma` / `.bvh`) work too
- **Game presets**: just pick RPG Maker MV / MZ, side-scroller, top-down and so on
- **Normal and chibi proportions** exported together
- **Automation**: batch processing from the command line, editing with scripts (JSON), and editing from AI apps (MCP)

## Samples

All of these come from the same VRM (64 px tall, enlarged 2x; normal proportions on the left, chibi on the right).

| Walk | Wave |
|:---:|:---:|
| ![Walk](docs/images/walk.gif) | ![Wave](docs/images/wave.gif) |
| **Run** | **Jump** |
| ![Run](docs/images/run.gif) | ![Jump](docs/images/jump.gif) |
| **Bow** | **Cheer** |
| ![Bow](docs/images/bow.gif) | ![Cheer](docs/images/cheer.gif) |
| **Idle (breathing)** | |
| ![Idle](docs/images/idle.gif) | |

The tool writes PNG images with the frames laid out like this.

| RPG Maker sheet (enlarged 2x) | Face icon (enlarged 2x) |
|:---:|:---:|
| ![RPG Maker sheet](docs/images/sheet-rpgmaker.png) | ![Face icon](docs/images/face.png) |

<details>
<summary>Show the standard sheet (8 directions x 1 idle frame + 8 walking frames)</summary>

![Standard sheet](docs/images/sheet-standard.png)

</details>

> Besides sheets for games, you can also export animated GIFs like the samples.
>
> The samples were rearranged to show two characters or eight directions together. The tool writes one GIF per motion and direction.
>
> The samples have a background color so they are easy to see. Exported images have a transparent background (GIFs can have a color too).

## Download

1. Open the [latest release](https://github.com/daicmod/VRM2DotPic/releases/latest) and download the file ending in `windows-amd64.zip`
2. Right-click the zip and choose "Extract All"
3. Start `VRMViewer.exe`

You need 64-bit Windows and graphics that support OpenGL 3.3 or later.

**If you see "Windows protected your PC"**: this appears because the exe is not signed. Make sure you got the file from this page, then choose "More info" and "Run anyway".

No VRM file is included. You can make one with [VRoid Studio](https://vroid.com/studio) or use one shared on sites such as [VRoid Hub](https://hub.vroid.com/).

Before using someone else's model, check its terms of use: whether you may modify it and use it in games.

### Language

The language follows your Windows display language: Japanese on Japanese Windows, English everywhere else. To change it, choose `日本語` or `English` in the "View" menu. Your choice is remembered and also applies to `vrmdot.exe`. For a single command, use `--lang en` or `--lang ja`.

## Making pixel art

1. Drop a VRM file on the `VRMViewer.exe` window
2. Open the "**Pixel art**" tab on the right
3. Choose what it is for under "Preset", and check the motions you want under "Motion"
4. Press "**Export pixel art**"
5. The animation plays right there. "Open folder" opens the folder with the images

<img src="docs/images/editor-dot.en.png" width="400" alt="The Pixel art tab">

### Presets

| Preset | Contents |
|---|---|
| Standard | 8 directions. 48 / 64 / 96 px tall |
| RPG Maker MV / MZ | 48x48 frames, 3 columns x 4 directions. File names start with `$`, which means one character per sheet |
| Side-scroller | Exact side view facing right. All motions on one sheet, with JSON |
| Top-down | 4 directions, camera looking down 35° |
| Isometric | 4 diagonals, camera looking down 30° |
| Face icon | One 96x96 face |

After picking one, you can freely change the size, directions, number of frames, colors and more. Keep your own settings with "Preset" > "Save to file…".

### Adjusting the result

- **Change the stride, arm swing or shade color**: open "Fine-tune motion and shading"
- **Limit the colors**: choose a `.gpl` / `.hex` / `.png` palette under "Palette", and only those colors are used
- **Use your own pose**: make a pose in the "Pose" tab, then check "Use the current pose for the idle frame"
- **Use your own body shape**: change it in the "Body" tab and export with "Normal" ("Chibi" makes the head even bigger)
- **Post on social media or a blog**: check "Also animated GIFs" to get one GIF per motion and direction, in a folder ending in `_gif`. You can choose the scale and background color
- **Use other software**: "JSON (Aseprite format)" adds frame positions and durations, and "Also separate PNGs" adds one image per frame

## Editing VRM files

You can also use the tool just to view and edit VRM files.

![The Pose tab](docs/images/editor-pose.en.png)

| Tab | What you can do |
|---|---|
| Face | Check and adjust expressions; register, overwrite and delete them |
| Pose | Drag the joint circles, rotate by number, save poses |
| Motion | Play the built-in motions, load motion files (`.vrma` / `.bvh`) |
| Body | Change how many heads tall the body is (for chibi characters), and the length and thickness of each part |
| Colors | Change colors, shades and outlines; adjust, replace and export textures; hide parts |
| Pixel art | Export sprite sheets |
| Info | Edit the title, author and so on; check the license |

To protect your original VRM, the first save always asks where to save (`original-name_edited.vrm` is suggested).

### Controls

| Control | Action |
|---|---|
| Left drag / right drag / wheel | Rotate / pan / zoom the view |
| `1` `2` `3` `4` | View from the front / diagonal / side / back |
| `5` / `Home` | Toggle orthographic view / show the whole body |
| `Ctrl+Z` / `Ctrl+Y` | Undo / redo |
| `Ctrl+O` / `Ctrl+S` / `Ctrl+Shift+S` | Open / save / save as |
| `Ctrl+P` | Save the view as a PNG with a transparent background |

Click the number to the right of a slider to type a value.

### Posing

- **Drag a hand or foot circle**: the elbow or knee bends naturally. Pull it out of reach and the spine and hips follow
- **Drag the hips circle**: the knees bend while the feet stay on the ground. Pull it high to lift the whole body
- **Drag the red square**: only the selected bone rotates

Circles move parallel to the screen. To move something forward or back, look from the side first, for example with the `3` key.

Uncheck "Move the whole body" to move only that arm or leg.

## Questions

### Can I use the pixel art in games and commercial work?

This tool adds no restrictions. Follow the terms of use of the original VRM model.

### My VRM does not open

VRM 0.x and 1.0 are supported. VRMs with compressed meshes (Draco / meshopt) cannot be opened.

### My motion file does not open

VRMA and BVH are supported (FBX and VMD are not). A BVH file with unusual joint names may not open.

### The model looks slightly different from other software

Rim lighting, MatCap, normal maps and UV animation are not displayed. The data is kept when you save the VRM.

### The eye color does not change

The eye color in pixel art follows the "Base color" of the iris. Changing only the iris texture has no effect.

### I found a bug or have a request

Please open an [issue](https://github.com/daicmod/VRM2DotPic/issues).

## Batch processing from the command line (advanced)

To process many models, use `vrmdot.exe` from the same zip. Images are saved in the last folder you name.

Open the folder with the exe in Explorer, type `cmd` in the address bar and press Enter to get a command window. In PowerShell, write `.\vrmdot` instead of `vrmdot`.

    vrmdot model.vrm out
    vrmdot model.vrm out --motion walk wave --variants chibi --sizes 64
    vrmdot model.vrm out --preset rpgmaker
    vrmdot model.vrm out --motion wave --dirs down --sizes 64 --gif-scale 4
    vrmdot models out

The last example processes every VRM in the `models` folder and saves each in `out\model-name` (subfolders are not searched).

<details>
<summary>All options</summary>

Individual options override the preset.

| Option | Meaning |
|---|---|
| `--preset rpgmaker` | `standard` / `rpgmaker` / `side` / `topdown` / `quarter` / `face`, or a saved preset `.json` |
| `--motion walk run` | `walk` / `run` / `jump` / `wave` / `idle` / `bow` / `cheer`, or a `.vrma` / `.bvh` file |
| `--variants normal chibi` | Normal and chibi proportions. Both if omitted |
| `--frames 8` | Frames per motion (2-32) |
| `--sizes 32 48` / `--cell 48x64` | Body height (12-256 px) and frame size (16-512 px). If you give only one, the other follows |
| `--dirs 4` / `--dirs down left right up` | Number of directions (1 2 4 8 16), or names or angles in order (0 = front, 90 = facing right) |
| `--elev 30` / `--framing bust` | How far the camera looks down (0-80) / what is shown (`full` / `bust` / `face`) |
| `--idle middle` | Position of the idle frame (`first` / `middle` / `none`). `only` exports just the idle frame |
| `--joined` / `--swap` | Put all motions on one sheet / swap rows and columns |
| `--margin 1` / `--gap 2` | Outer margin / gap between frames (px) |
| `--colors 24` / `--palette colors.gpl` | Number of colors (6-64) / palette to use (up to 256 colors) |
| `--json` / `--split` | Also write an Aseprite-format JSON / one PNG per frame |
| `--gif` | Also write animated GIFs (one per motion and direction) |
| `--gif-scale 2` / `--gif-back "#ffffff"` | GIF scale (1-8) / background color (transparent if omitted). `--gif` can be left out |
| `--prefix text` | Text before file names |
| `--expr Joy=1` / `--pose pose.json` | Expression (names depend on the model) / pose for the idle frame |
| `--no-eyes` | Do not draw eye pixels (for closed eyes) |
| `--config settings.json` | Use settings saved under "Fine-tune motion and shading" |
| `--time` | Show timings |
| `--lang en` | Language of messages (`en` / `ja`) |

In a standard sheet, rows are directions and columns are frames (the idle frame is leftmost). Sheets exported together with the same proportions and size share the same colors across all motions.

In a batch, files that cannot be opened are skipped and the rest continue. The exit code is 1 if anything failed.

</details>

## Editing a VRM with a script (advanced)

`vrmdot script` edits a VRM by following a JSON script. It is handy for repeating the same changes on many models.

For example, this script, `edit.json`, makes the body 5 heads tall, tints the hair red and draws a picture for checking.

```json
[
  {"op": "body.heads", "heads": 5},
  {"op": "material.set", "material": "HAIR", "color": "#ffc0d0"},
  {"op": "render", "path": "check.png", "az": [0, 90]}
]
```

    vrmdot script model.vrm edit.json new.vrm
    vrmdot new.vrm out --variants normal

The first line makes the edited `new.vrm`, and the second turns it into pixel art. If a command fails, `new.vrm` is not written.

A script can make the pixel art too. Add this line at the end of the script above (with a `,` after the previous line) to write sheets to the `sheets` folder, plus `check.gif`, which shows all directions in one picture. You can leave out `new.vrm` if you do not need the VRM.

```json
  {"op": "sprite", "out": "sheets", "motions": ["walk", "wave"], "preview": "check.gif"}
```

Colors are multiplied with the original texture. Material names (`HAIR` in the example) depend on the model. To list them, save the following as `list.json` and run `vrmdot script model.vrm list.json`.

```json
[{"op": "list", "what": "materials"}]
```

<details>
<summary>All commands</summary>

| Command | Meaning |
|---|---|
| `info` / `list` / `mesh.measure` / `json.get` | Get a summary, lists of bones, materials, expressions and so on, the extent of vertices, or the internal JSON |
| `body.set` / `body.heads` / `body.reset` | Body shape, heads tall, reset |
| `mesh.edit` | Move vertices directly (move, scale, rotate, inflate, smooth) |
| `material.set` | Colors, shades, outlines, visibility |
| `texture.adjust` / `texture.replace` / `texture.export` | Adjust, replace and export textures |
| `face.set` / `expression.save` / `expression.delete` | Change the face; register and delete expressions |
| `pose.rotate` / `pose.move` / `pose.motion` / `pose.load` / `pose.save` / `pose.reset` | Poses |
| `meta.set` / `json.set` | Change the title, author and so on, or the internal JSON |
| `render` | Draw the current state to a PNG |
| `sprite` | Make sprite sheets and a GIF for checking |
| `open` / `save` / `undo` | Open, save, undo |

Run `vrmdot script --help` to see how to write each one.

Poses and unregistered expressions are not saved in the VRM. Save a pose with `pose.save` to use it with `--pose` when making pixel art.

</details>

## Editing with AI (MCP)

Connect an AI app that supports [MCP](https://modelcontextprotocol.io/), and you can edit a VRM by asking, for example, "make the hair blue and the body a little shorter". The AI checks its work by looking at pictures of the result.

In Claude Code, register it like this (change the path to where you put the exe).

    claude mcp add vrmdot -- C:\Tools\VRM2DotPic\vrmdot.exe mcp

For apps with a settings file (such as Claude Desktop), add this.

```json
{
  "mcpServers": {
    "vrmdot": {
      "command": "C:\\Tools\\VRM2DotPic\\vrmdot.exe",
      "args": ["mcp"]
    }
  }
}
```

Then tell the AI where your VRM file is and what you want.

- It can make pixel art too. Try "export walking and waving sheets to `C:\Games\sprites`, with a GIF so I can check the motion"
- Information about the model and the pictures are sent to the AI you connect
- To keep your original file, ask the AI to save under a different name

## License

[MIT License](LICENSE). Free for commercial and non-commercial use. The license of the Go standard library included in the exe is in [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES).

The sample images use "AvatarSample_A" by VRoid Project. The model and its images are not covered by the MIT License; they follow the [model's terms of use](https://hub.vroid.com/license?allowed_to_use_user=everyone&characterization_allowed_user=everyone&corporate_commercial_use=allow&credit=unnecessary&modification=allow&personal_commercial_use=profit&redistribution=allow&sexual_expression=allow&version=1&violent_expression=allow).

To build or modify the source, see the [developer notes](docs/DEVELOPMENT.md) (in Japanese).
