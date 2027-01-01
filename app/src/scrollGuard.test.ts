import { describe, expect, test } from "nsh/test";
import { createScrollAnchorState, evaluateChatScroll } from "./scrollGuard";

describe("evaluateChatScroll", () => {
  test("stays pinned and requests followBottom when content grows sharply while at bottom", () => {
    const s = createScrollAnchorState();
    // Sitting at the bottom of a 1200px list in a 600px viewport.
    const r1 = evaluateChatScroll(s, true, {
      offset: { x: 0, y: 600 },
      size: { width: 800, height: 600 },
      contentSize: { width: 800, height: 1200 },
    });
    expect(r1).toEqual({ pinned: true, followBottom: false });

    // A 300px reply + collaboration card appends in one burst; offset.y hasn't moved yet.
    const r2 = evaluateChatScroll(s, true, {
      offset: { x: 0, y: 600 },
      size: { width: 800, height: 600 },
      contentSize: { width: 800, height: 1500 },
    });
    expect(r2).toEqual({ pinned: true, followBottom: true });
  });

  test("immediately unpins when the user scrolls upward", () => {
    const s = createScrollAnchorState();
    evaluateChatScroll(s, true, {
      offset: { x: 0, y: 600 },
      size: { width: 800, height: 600 },
      contentSize: { width: 800, height: 1200 },
    });
    const r2 = evaluateChatScroll(s, true, {
      offset: { x: 0, y: 420 },
      size: { width: 800, height: 600 },
      contentSize: { width: 800, height: 1200 },
    });
    expect(r2).toEqual({ pinned: false, followBottom: false });
  });

  test("never pulls the user back down once unpinned even if new content arrives", () => {
    const s = createScrollAnchorState();
    evaluateChatScroll(s, false, {
      offset: { x: 0, y: 300 },
      size: { width: 800, height: 600 },
      contentSize: { width: 800, height: 1200 },
    });
    const r2 = evaluateChatScroll(s, false, {
      offset: { x: 0, y: 300 },
      size: { width: 800, height: 600 },
      contentSize: { width: 800, height: 1600 },
    });
    expect(r2).toEqual({ pinned: false, followBottom: false });
  });
});
