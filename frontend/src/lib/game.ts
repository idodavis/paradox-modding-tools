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
