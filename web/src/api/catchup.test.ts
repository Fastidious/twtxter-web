import { describe, expect, it } from "vitest";
import { mergeFresh } from "./catchup";
import type { Conversation, Twt } from "./types.gen";

const twt = (hash: string, extra: Partial<Twt["state"]> = {}) => ({ hash, state: { read: false, ...extra } }) as unknown as Twt;
const conv = (rootHash: string, activeAt: number) => ({ rootHash, activeAt, replies: 0 }) as unknown as Conversation;

describe("mergeFresh", () => {
  it("counts twts the list doesn't show, and changes the others in place", () => {
    const data = {
      pages: [{ items: [twt("b", { held: { releaseAt: 1 } }), twt("c")] }, { items: [twt("d")] }],
      pageParams: [undefined, "c"],
    };
    const { data: out, added } = mergeFresh(data, [twt("a"), twt("b"), twt("c")]);
    expect(added).toBe(1);
    expect(out.pages[0]?.items.map((t) => t.hash)).toEqual(["b", "c"]);
    expect(out.pages[0]?.items[0]?.state.held).toBeUndefined();
    expect(out.pages[0]?.items[1]).toBe(data.pages[0]?.items[1]);
    expect(out.pages[1]).toBe(data.pages[1]);
    expect(out.pageParams).toBe(data.pageParams);
  });

  it("leaves a list that hasn't changed as it was", () => {
    const data = { pages: [{ items: [twt("a"), twt("b")] }] };
    const { data: out, added } = mergeFresh(data, [twt("a"), twt("b")]);
    expect(out).toBe(data);
    expect(added).toBe(0);
  });

  it("doesn't count the viewer's own twts, nor conversations they last wrote in", () => {
    const data = { pages: [{ items: [twt("b")] }] };
    const { added } = mergeFresh(data, [twt("a", { own: true }), twt("b")]);
    expect(added).toBe(0);
    const convs = { pages: [{ items: [conv("x", 10)] }] };
    const mine: Conversation = { ...conv("x", 20), latest: twt("r", { own: true }) };
    const theirs: Conversation = { ...conv("y", 30), latest: twt("s") };
    expect(mergeFresh(convs, [theirs, mine]).added).toBe(1);
  });

  it("doesn't count twts further down than the list has loaded", () => {
    const old = (hash: string, createdAt: number) => ({ ...twt(hash), createdAt });
    const page = { items: [old("b", 20), old("c", 10)] };
    const fresh = [old("a", 30), old("c", 10), old("d", 5)];
    expect(mergeFresh({ pages: [{ ...page, next: "10:c" }] }, fresh).added).toBe(1);
    // With nothing further down, one written long ago is new too.
    expect(mergeFresh({ pages: [page] }, fresh).added).toBe(2);
  });

  it("counts a conversation with new replies as new", () => {
    const data = { pages: [{ items: [conv("x", 10), conv("y", 5)] }] };
    const { data: out, added } = mergeFresh(data, [conv("y", 20), conv("x", 10)]);
    expect(added).toBe(1);
    expect(out.pages[0]?.items.map((c) => c.rootHash)).toEqual(["x", "y"]);
    expect(out.pages[0]?.items[1]?.activeAt).toBe(20);
  });
});
