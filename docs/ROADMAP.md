# Roadmap

What is planned for Paradox Modding Tools. Nothing here has a date, and the order can change. What PMT already does is
in [FEATURES.md](FEATURES.md), and what each version added is in the
[release notes](https://github.com/idodavis/paradox-modding-tools/releases).

Want something sooner? Give its
[roadmap issue](https://github.com/idodavis/paradox-modding-tools/issues?q=is%3Aissue+label%3Aroadmap) a 👍, or open a
feature request.

## Short term

- **A board for the roadmap** on GitHub, with an issue for each item here and for each feature request, so you can
  follow them.
- **Unused content in Health:** traits, events and other definitions nothing uses, and localization keys nothing reads,
  shown as hints and never as errors.

## Medium term

### Starting a mod

- **Mod templates:** a first screen that asks what you want to make, such as a change to vanilla, something new, a
  translation, a compatibility patch between mods, or a fix for an abandoned mod. It sets up the workspace and opens
  the page for it.

### Editing

- **Patching a replaced file:** when a game patch changes a vanilla file your mod replaces, open your copy and carry
  your changes over to the new one.

### The Visual view

- **Click through a GUI window** as in the game, so its tabs, buttons and panels work.
- **Preview values:** a data function such as `[Character.GetName]` shows text or a number you give it, or one read from
  a save game.

### Almanac

- **An event's own window**, drawn as the game draws it.
- **Lenses** on an event's chain, each turned on or off: what is broken in it (an event id that does not exist, a link
  a replaced file breaks, an event nothing fires, a loop), what your mod adds, overrides or cuts off in vanilla's
  chains, what else uses the same on_action or decision, and where a mod's own chains start and stop.
- **Loops drawn whole**, beside the left to right view that folds them.
- **More of each game:** laws, religions, organizations, governments and others, beside goods, buildings, technologies
  and events.

### Health and publishing

- **A key written twice where the game takes one**, such as two `title`s in one event, once a source says which keys
  take a single value.
- **More of the game's logs** besides `error.log`, with the mods most likely at fault.

### Outside PMT

- **A language server (LSP)**, so other editors get PMT's hover, completion, go to definition and checks.

## Long term

- **Forms:** change a trait, a culture, a decision or anything else without writing script.
- **A visual editor** for GUI windows and coats of arms: add, move and resize parts on the picture.
- **A viewer** for the games' 3D models.
- **A map editor**, starting with CK3's provinces and titles.
- **A title editor** for CK3's landed titles, as the tree they form.
- **A dynasty viewer** for CK3's characters, houses and dynasties.
