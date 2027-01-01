export const CODE_START = [
  "Open a file of your mod in the explorer on the left. The game files below it are read-only.",
  "Rest the pointer on any word to see what it is. Ctrl click goes to where it is defined.",
  "Save with Ctrl S. Problems show as squiggles, and all of them in the Problems panel, Ctrl J.",
];

export const CODE_HELP = [
  {
    heading: "Explorer",
    text: "Files shows Your Mods in load order, then External Mods, Folders and Game Files. External Mods and Game Files are read-only. A click on a header folds its section, and the open ones take its height. Drag the line between two to change their heights, or double click it to make both the same. The buttons of a header show while the pointer is on its section: one is Collapse all, or Expand all while everything in the section is folded. Alt click opens or folds a folder with all in it, and opens a file to the side; in Definitions it opens or folds a line with all in it. New makes a file or folder where a row is picked. Drag a file from the game or an external mod onto one of your mods or folders to copy it there, to the same path. Between your own mods and folders a drag moves the file to the folder you drop it on, and with Ctrl it copies. Files dropped from the system's file manager, or copied there on Windows and pasted with Ctrl V, are copied in. Ctrl C, Ctrl X, Ctrl V and Delete work on the picked rows; a cut row is dim until it is pasted, and Escape gives the cut up. Enter opens the file to type in and Space shows it, Ctrl Left folds everything, and letters go to the next name that begins with them. Find in folder… in a folder's right-click menu searches the text of its files, and Open in integrated terminal starts a shell in the folder, or in the one a file is in. F3, or the filter button in a section's header, filters that section's files by path, in folders you have not opened too; the button again or Escape clears the filter.",
  },
  {
    heading: "Folders",
    text: "Folders lists folders that are no mods, such as scripts, code or assets, and Agent Notes, where your agents start. The + in its header adds one, and Remove from workspace in its right-click menu takes it out and leaves it on disk. The game reads nothing there, so Problems, Health and Almanac leave its files out. Editing, search, git, the Terminal and agents work there as in a mod. Search and Ctrl P skip hidden folders and what a .gitignore leaves out, such as node_modules.",
  },
  {
    heading: "Definitions",
    text: "Definitions, beside Files in the explorer, lists what each mod and the game define: events, traits, decisions and the rest, in groups, with their titles and their keys. A click opens a definition in a preview tab and a double click keeps the tab. Its right-click menu finds its references, overrides it in a mod and shows its file in Files. For the definitions of one file, click the file's name above the script.",
  },
  {
    heading: "Deleting Files",
    text: "A deleted file goes to PMT's trash, and Undo in the message that follows brings it back. Deleting a mod's root folder in the explorer also removes it from this workspace.",
  },
  {
    heading: "Tabs",
    text: "A single click opens a file in a preview tab that the next single click replaces; a double click or an edit keeps it, and a double click puts the caret in it. Ctrl Tab goes to the last tab, and shows the open tabs while you hold Ctrl. Drag a tab to another group, or out to a window of its own; drag files from the explorer onto the editor to open them there, or beside it. A tab's right-click menu closes the others, the tabs to its right, the saved ones or all of them, asking once whether to save what is not saved; Reveal in explorer selects its file in the explorer. The open tabs come back when you reopen the workspace, unless Restore Tabs is off in Settings.",
  },
  {
    heading: "Hover, Go To and Rename",
    text: "Rest the pointer on any word of script for what it is and where it is defined. Ctrl click goes to a definition, F2 renames a definition in every mod file, and completion offers what fits the block you are in.",
  },
  {
    heading: "Problems",
    text: "Problems show as squiggles and with quick fixes. The fix for a missing localization key adds it to the file that has your mod's other keys like it. The Problems panel (Ctrl J) lists them for the open files, then what Health's Compatibility says of those files.",
  },
  {
    heading: "Search and Quick Open",
    text: "Ctrl P lists the files you opened last and finds any other by its path, from two letters on. Ctrl Shift F searches the files' text and can replace it.",
  },
  {
    heading: "The Editor's Right-Click Menu",
    text: "The editor's right-click menu also finds what fires an event, an on action, a decision or a scripted effect, listed in the sidebar's search; looks the key up in the Wiki pane, in the lexicon or its file's page; and compares a mod's file with the game's copy or with another file you pick. Ctrl Shift D compares the active file with its last commit.",
  },
  {
    heading: "Going Back",
    text: "Alt Left and Alt Right, or the mouse's back and forward buttons, go back and forward through the places you jumped between: a definition, a search hit, a file opened, a tab switched to, or a move of the caret of more than ten lines. Each window keeps its own last 50.",
  },
  {
    heading: "The Search in the Top Bar",
    text: "Ctrl K opens the search over everything at once: settings, commands and pages, workspaces, help, definitions by the title the game shows or by their key, and files. With nothing typed it lists the files and commands you used last. Type > first for commands and settings alone, @ for definitions or # for localization keys; Backspace in the empty box brings all back. Enter turns a switch, a page or a check on or off at once; a setting with a value opens where it is set. A definition of the game or of an external mod has a button in its row that overrides it in a mod. Compare this mod with Steam opens Publish's compare for the active file's mod.",
  },
  {
    heading: "Visual View",
    text: "A coat of arms file opens as its script, unless Open in Visual View is on in Settings. The Visual button at the end of the tabs, or Ctrl Shift V, draws the coat in that tab, and Script goes back. The coat's name over the picture opens a gallery of the file's coats, and the buttons over the picture are Save, the coat's frame, Grid, the code beside the picture and the panel, which lists the coat's layers. The panel starts closed and opens when you click a layer. Its button opens and closes it, and dragging its edge past its least width closes it too; the code beside the picture opens and closes the same way. A Markdown file has a Rich Text button instead, which shows the text as it reads, to edit there, and Source goes back. Only the paragraph, list or table you type in is written again; all else in the file stays as it was. A part that rich text cannot hold, such as raw HTML, shows as it is written, to edit in Source.",
  },
  {
    heading: "Wiki",
    text: "The Wiki button at the end of the editor's tabs (Ctrl Shift W) opens the wiki's pages for the file you are in, and the Lexicon of the game's triggers, effects and scope types.",
  },
  {
    heading: "Source Control",
    text: "Source Control, the sidebar's third view, runs the git installed on your computer on each mod and folder that is in a repository. Each repository has a section of its own, named for its first mod or folder, with its branch, its commit box and its changes; mods that share a repository are counted in its header, and its commit, refresh and other actions show when the pointer is on the header. The Graph at the bottom shows the log of the active file's repository, or of the one you pick in its header. Commit in the top bar's search opens the active file's repository's commit box, and asks which repository when the file is in none. Diffs open as tabs. When a pull or a merge stops at a conflict, resolve the files in the editor and stage them, then press Commit the merge, or Abort the merge to go back; where git is set to rebase when it pulls, the two are Continue the rebase and Abort the rebase. Git Output, in the panel, shows each command you ran and what git printed.",
  },
  {
    heading: "Terminal",
    text: "Ctrl ` shows or hides the Terminal. New shell asks which mod or folder to open in when the workspace has more than one; with one it opens there, and with none in your home folder. The shell that starts when Terminal opens is in the active file's mod or folder. Default Shell, in Settings under Tools, picks the shell.",
  },
];
