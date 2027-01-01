import type { DiffViewRef } from "nsh/base";
import { word } from "./collabText";

export type AddDiffQuote = (roomId: string, quote: string) => void;
type SelectionSource = Pick<DiffViewRef, "selectedLines" | "lineInfo" | "selectedText" | "files">;

// DiffView indices count displayed lines, but a patch may skip most of a
// file. Use its actual gutter numbers and reject ranges across hidden gaps.
export async function readDiffQuote(source: SelectionSource, copy: string, base: string) {
  const range = await source.selectedLines();
  if (!range) throw new Error(word("lineSelect"));
  const { side, start, end } = range;
  const [first, last, text, files, stillSelected] = await Promise.all([
    source.lineInfo(side, start),
    source.lineInfo(side, end),
    source.selectedText(),
    source.files(),
    source.selectedLines(),
  ]);
  if (
    !first ||
    !last ||
    first.file !== last.file ||
    last.number - first.number !== end - start ||
    stillSelected?.start !== start ||
    stillSelected.end !== end ||
    stillSelected.side !== side ||
    !text.trim()
  ) {
    throw new Error(word("lineSelect"));
  }
  const file = files[first.file ?? 0];
  if (!file || file.binary) throw new Error(word("lineSelect"));
  const path = side === "old" ? file.oldPath || file.path : file.path;
  const where = path + ":L" + first.number + (end === start ? "" : "-L" + last.number);
  const title = [
    word("copyMode"),
    copy,
    base.slice(0, 8),
    where,
    word(side === "new" ? "newVersion" : "oldVersion"),
  ].join(" · ");
  if (Array.from(text).length > 24000) throw new Error(word("excerptLong"));
  return { title, text };
}
