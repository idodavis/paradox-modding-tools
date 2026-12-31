/** Stops a closing menu or dialog from taking the focus back from what one of its items gave it to. */
export function keepMovedFocus(event: Event): void {
  const focused = document.activeElement;
  if (focused !== document.body && !(event.target as Element).contains(focused))
    event.preventDefault();
}
