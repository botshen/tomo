import { expect, test } from "nsh/test";
import { eventDecoder, watchRoom, type RoomEvent } from "./roomStream";

test("SSE decodes UTF-8 across chunks, ignores heartbeats and handles multiple frames", () => {
  const events: RoomEvent[] = [];
  const feed = eventDecoder((event) => events.push(event));
  const encoder = new TextEncoder();
  const frame = 'data: {"type":"snapshot",\r\ndata: "room_id":"测试🌊"}\r\n\r\n';
  for (const byte of encoder.encode(": connected\n\n" + frame)) feed(new Uint8Array([byte]));
  feed(encoder.encode(": ping\n\n" + frame + frame));
  expect(events.map((e) => e.room_id)).toEqual(["测试🌊", "测试🌊", "测试🌊"]);
});

test("stream reconnects after EOF, falls back once and stops on room change", async () => {
  let calls = 0;
  let canceled = false;
  const seen: string[] = [];
  const connected: boolean[] = [];
  const stop = watchRoom(
    "unused",
    (e) => seen.push(e.room_id),
    async () => ({ type: "snapshot", room_id: "fallback" }),
    async () => {
      calls++;
      const body = new ReadableStream<Uint8Array>({
        cancel() {
          canceled = true;
        },
        start(controller) {
          controller.enqueue(
            new TextEncoder().encode(`data: {"type":"snapshot","room_id":"${calls}"}\n\n`),
          );
          if (calls === 1) controller.close();
        },
      });
      return new Response(body);
    },
    (online) => connected.push(online),
  );
  await new Promise((resolve) => setTimeout(resolve, 1200));
  stop();
  expect(seen).toEqual(["1", "fallback", "2"]);
  expect(calls).toBe(2);
  expect(canceled).toBe(true);
  expect(connected).toEqual([true, false, true]);
});
