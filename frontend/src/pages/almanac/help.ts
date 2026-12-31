export const ALMANAC_START = [
  "Pick a good, a building, a technology or an event in the list on the left, or on the start page.",
  "Search narrows the list you are on, and a tab picks goods, buildings, technologies or events.",
  "With nothing picked, the page offers the game's goods, building groups and technologies, the definitions your mods add or change, and the ones you opened last.",
];

export const ALMANAC_HELP = [
  {
    heading: "Subject",
    text: "The list on the left holds the game's goods, buildings, technologies and events, each tab under the game's own groups. Click a row to make it the subject; Back and Forward step through what you opened. In Code, Ctrl Shift G opens the definition under the cursor. Every subject is drawn on one canvas: the subject in the middle, what leads to it on its left, what it leads to on its right.",
  },
  {
    heading: "The Canvas",
    text: "Click a node to select it and light its path to the subject; the wires that touch it say what they do. Double-click a node to make it the subject. Every node carries the dot of the mod or game that writes it, and From hides what only unchecked origins define. Fit shows the whole canvas, and the map in the corner pans and zooms it.",
  },
  {
    heading: "A Good",
    text: "The building lines that make a good stand on its left, each with how it makes it: produces an amount, boosts by a share, or gives it when a need is met. What those lines take stands one step further out. The buildings and needs that take the good stand on its right. A side of more than twelve is drawn as the game's own groups: click a group to open it to its first eight, and its detail lists the rest. Available by keeps only what a technology of that era or an earlier one unlocks.",
  },
  {
    heading: "A Building",
    text: "A building is opened in the middle: its levels side by side as a table, then its production methods, with the goods it takes on its left and the goods it makes on its right. Click a production method to run it in its group, and With these methods follows your picks. An amount is for one level of the building at full employment, unless it says for the building. What holds only under a condition is in the detail.",
  },
  {
    heading: "A Technology",
    text: "Whole tree draws every technology of the tree, with the chain of the selected one lit: what it needs and what it leads to. Only its chain draws that chain alone. A technology stands in the middle of what it leads to, and a second requirement is a dashed wire. The arrows turn the tree left to right or top to bottom. An EU5 age can also show the advances of one country, culture or religion. CK3's innovations have no prerequisites, so they are a grid of era by group.",
  },
  {
    heading: "Detail",
    text: "The last button of the row over the canvas opens the detail of what is selected: what it is, what it says in the game's words, its links both ways, and its script. Click anything it names to open that in Almanac. Open in Code goes to its definition. If it replaces the game's copy, you can compare the two.",
  },
  {
    heading: "An Event",
    text: "An event, an on action, a decision, a message or a scripted effect is drawn as what fires it and what it fires. Show picks which of those are drawn, From which origins, Through scripted effects follows an effect to what it fires, and Reach sets how deep and how many nodes. Reset puts them back. A dashed node is one the depth stopped at, and an N more group holds the rest: click either to open it, and Collapse all closes what you opened.",
  },
  {
    heading: "What Almanac Does Not Work Out",
    text: "A weight is the number written, marked ± where blocks change it, never worked out. A trigger is shown, never evaluated. A delay written as a value or a name is not put in order. A CK3 message sent without a type is not drawn.",
  },
];
