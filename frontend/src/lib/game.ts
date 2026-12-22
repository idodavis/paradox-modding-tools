import iconCK3 from "@/assets/Icon_CK3.png";
import iconEU5 from "@/assets/Icon_EUV.png";
import iconVic3 from "@/assets/Icon_Vic3.png";
import { ID } from "@internal/install";

const GAME_ICONS: Record<string, string> = {
  [ID.CK3]: iconCK3,
  [ID.EU5]: iconEU5,
  [ID.Vic3]: iconVic3,
};

/** Returns the address of a game's icon, and undefined for a game PMT has none of. */
export function findGameIcon(game: string) {
  return GAME_ICONS[game];
}

/** An icon a database is drawn with where its key, or one word of it, is among the words. */
interface DatabaseIcon {
  icon: string;
  words: string[];
}

// The first that takes a database is its icon, so a place stands before politics and
// state_traits is a place.
const DATABASE_ICONS: DatabaseIcon[] = [
  { icon: "i-lucide-app-window", words: ["events", "event"] },
  {
    icon: "i-lucide-timer",
    words: ["on_action", "on_actions", "messages", "messagetypes", "message"],
  },
  { icon: "i-lucide-zap", words: ["scripted_effects", "effect_localization"] },
  {
    icon: "i-lucide-list-checks",
    words: [
      "scripted_triggers",
      "script_values",
      "trigger_localization",
      "scripted_rules",
      "scripted_lists",
    ],
  },
  {
    icon: "i-lucide-mouse-pointer-click",
    words: [
      "decisions",
      "decision",
      "interactions",
      "diplomatic",
      "decrees",
      "actions",
      "missions",
      "treaty",
      "treaties",
    ],
  },
  {
    icon: "i-lucide-text",
    words: [
      "localization",
      "animations",
      "graphics",
      "illustrations",
      "flag",
      "colors",
      "names",
      "portraits",
      "portrait",
    ],
  },
  {
    icon: "i-lucide-map-pin",
    words: [
      "regions",
      "region",
      "locations",
      "location",
      "districts",
      "provinces",
      "province",
      "area",
      "state",
      "map",
    ],
  },
  {
    icon: "i-lucide-factory",
    words: [
      "buildings",
      "building",
      "goods",
      "production",
      "company",
      "needs",
      "industry",
      "employment",
      "harvest",
      "trade",
    ],
  },
  {
    icon: "i-lucide-lightbulb",
    words: [
      "technologies",
      "advances",
      "innovations",
      "eras",
      "age",
      "men",
      "unit",
      "units",
      "accolade",
    ],
  },
  {
    icon: "i-lucide-flag",
    words: [
      "laws",
      "law",
      "amendments",
      "governments",
      "government",
      "policy",
      "parliament",
      "political",
      "interest",
      "bloc",
      "institutions",
      "institution",
      "cultures",
      "culture",
      "struggle",
      "contracts",
      "religious",
      "religions",
      "religion",
      "gods",
      "pop",
      "traits",
      "trait",
      "subject",
      "countries",
      "country",
      "languages",
      "estates",
      "estate",
      "faiths",
      "dynasties",
      "dynasty",
    ],
  },
  {
    icon: "i-lucide-target",
    words: [
      "journal",
      "objectives",
      "objective",
      "story",
      "achievements",
      "disasters",
      "situations",
      "situation",
      "tutorial",
      "ai",
    ],
  },
];

/** Returns the icon a database is drawn with, by its key: a box for a database of no row. */
export function findDatabaseIcon(database: string) {
  const words = [...database.split("_"), database];

  return (
    DATABASE_ICONS.find((databaseIcon) => databaseIcon.words.some((word) => words.includes(word)))
      ?.icon ?? "i-lucide-box"
  );
}
