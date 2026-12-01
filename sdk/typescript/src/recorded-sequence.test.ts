/**
 * Cross-SDK acceptance vectors for a record's recorded `seq` (ATB-R6).
 *
 * The fixture in `test/fixtures/recorded-sequence-vectors.json` is shared with
 * the Go and Python suites. Every mutated record is otherwise valid: its stored
 * hash is the hash of the event at the expected integer position, so a
 * rejection is attributable to the recorded sequence value rather than to a
 * hash mismatch or a different canonicalisation.
 */

import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, describe, expect, it } from "vitest";
import { Bundle } from "./bundle.js";
import { MAX_ABS_SEQ, isRecordedSeq } from "./event.js";

interface SeqVector {
  id: string;
  raw_seq: string | null;
}

interface SeqFixture {
  max_abs_seq: number;
  positive: SeqVector[];
  negative: SeqVector[];
}

const VECTOR_PATH = resolve(
  dirname(fileURLToPath(import.meta.url)),
  "../../../test/fixtures/recorded-sequence-vectors.json"
);
const VECTORS = JSON.parse(readFileSync(VECTOR_PATH, "utf8")) as SeqFixture;

const tempDirs: string[] = [];

afterEach(() => {
  for (const dir of tempDirs.splice(0)) {
    rmSync(dir, { recursive: true, force: true });
  }
});

function mutatedBundle(rawSeq: string | null): string {
  const dir = mkdtempSync(join(tmpdir(), "atb-seq-vector-"));
  tempDirs.push(dir);
  const path = join(dir, "bundle.atb");

  const bundle = new Bundle({ path });
  bundle.append("ai.tool.exec", { ok: true });
  bundle.save(path);

  const lines = readFileSync(path, "utf8").split("\n");
  const record = lines[1];
  expect(record).toContain('"seq":1');
  lines[1] =
    rawSeq === null
      ? record.replace(/"seq":1,\s*/, "")
      : record.replace(/"seq":1/, `"seq":${rawSeq}`);
  if (rawSeq !== "1") {
    expect(lines[1]).not.toBe(record);
  }
  writeFileSync(path, lines.join("\n"), "utf8");
  return path;
}

describe("recorded seq acceptance vectors", () => {
  it("uses the documented signed 53-bit range", () => {
    expect(MAX_ABS_SEQ).toBe(VECTORS.max_abs_seq);
    expect(MAX_ABS_SEQ).toBe(2 ** 53 - 1);
  });

  it.each(VECTORS.positive.map((vector) => [vector.id, vector.raw_seq] as const))(
    "verifies the positive vector %s",
    (_id, rawSeq) => {
      const loaded = Bundle.load(mutatedBundle(rawSeq));
      expect(loaded.verify().signatures).toEqual([]);
    }
  );

  it.each(VECTORS.negative.map((vector) => [vector.id, vector.raw_seq] as const))(
    "rejects the negative vector %s",
    (_id, rawSeq) => {
      expect(() => {
        const loaded = Bundle.load(mutatedBundle(rawSeq));
        loaded.verify();
      }).toThrowError(/seq/);
    }
  );

  it.each(["1.0", "1e0"])(
    "rejects the non-integer seq lexeme %s before JSON.parse",
    (token) => {
      expect(() => Bundle.load(mutatedBundle(token))).toThrowError(
        /integer lexeme/
      );
    }
  );

  it("rejects a non-integer duplicate seq member", () => {
    // JSON.parse keeps the last duplicate member and normalises 1.0 to 1, so
    // the lexeme guard must inspect every seq member, not only the first.
    expect(() => Bundle.load(mutatedBundle('1,"seq":1.0'))).toThrowError(
      /integer lexeme/
    );
  });

  it("rejects booleans, floats, and unsafe integers by value", () => {
    expect(isRecordedSeq(1)).toBe(true);
    expect(isRecordedSeq(true)).toBe(false);
    expect(isRecordedSeq(1.5)).toBe(false);
    expect(isRecordedSeq(MAX_ABS_SEQ + 1)).toBe(false);
  });

  it("keeps floats and nested seq fields in event data valid", () => {
    const dir = mkdtempSync(join(tmpdir(), "atb-seq-data-"));
    tempDirs.push(dir);
    const path = join(dir, "bundle.atb");
    const bundle = new Bundle({ path });
    bundle.append("ai.tool.exec", {
      score: 1.5,
      ratio: 0.25,
      nested: { seq: 2.5, values: [1.25] },
    });
    bundle.save(path);

    const loaded = Bundle.load(path);
    expect(loaded.verify().signatures).toEqual([]);
  });
});
