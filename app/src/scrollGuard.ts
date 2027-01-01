import type { ScrollEvent } from "nsh";

export interface ScrollAnchorState {
  lastOffsetY: number;
  lastContentHeight: number;
  initialized: boolean;
}

export function createScrollAnchorState(): ScrollAnchorState {
  return { lastOffsetY: 0, lastContentHeight: 0, initialized: false };
}

export interface ScrollPinUpdate {
  pinned: boolean;
  /** True when the list stayed pinned while content grew sharply past the threshold. */
  followBottom: boolean;
}

/**
 * Updates bottom-pin state without falsely unpinning when streaming text or a
 * newly appended collaboration card increases contentSize.height faster than
 * the native autoscroll threshold. User upward scrolling always unpins at once.
 */
export function evaluateChatScroll(
  state: ScrollAnchorState,
  wasPinned: boolean,
  e: Pick<ScrollEvent, "offset" | "size" | "contentSize">,
  nearThreshold = 96,
): ScrollPinUpdate {
  const y = e.offset.y;
  const h = e.contentSize.height;
  const dist = h - (y + e.size.height);
  const fits = h <= e.size.height + 24;
  const nearBottom = dist <= nearThreshold || fits;

  const prevY = state.lastOffsetY;
  const prevH = state.lastContentHeight;
  const hadPrev = state.initialized;
  state.lastOffsetY = y;
  state.lastContentHeight = h;
  state.initialized = true;

  if (nearBottom) {
    return { pinned: true, followBottom: false };
  }

  // User explicitly scrolled upward -> immediately release bottom pin.
  if (hadPrev && y < prevY - 4) {
    return { pinned: false, followBottom: false };
  }

  // While pinned at the bottom, sudden content growth (e.g. a multi-row card
  // or large Markdown reply appearing at once) should keep following the end
  // rather than snapping out of pinned mode.
  if (wasPinned && hadPrev && h > prevH + 4 && y >= prevY - 4) {
    return { pinned: true, followBottom: true };
  }

  return { pinned: false, followBottom: false };
}
