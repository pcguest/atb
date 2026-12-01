import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  Bundle,
  BundleResourceLimitError,
  readChunksBounded,
} from "./bundle.js";

// Simulated short reads: when `cap` is positive, every readSync is capped to
// `cap` bytes, so a caller that treats `read < want` as EOF truncates input
// larger than the cap.
const fsProbe = vi.hoisted(() => ({
  cap: 0,
  bytesRead: 0,
  requests: [] as number[],
}));

vi.mock("node:fs", async (importOriginal) => {
  const actual = await importOriginal<typeof import("node:fs")>();
  const actualReadSync = actual.readSync as unknown as (
    fd: number,
    buffer: NodeJS.ArrayBufferView,
    offset: number,
    length: number,
    position: number | null
  ) => number;
  return {
    ...actual,
    readSync: (
      fd: number,
      buffer: NodeJS.ArrayBufferView,
      offset: number,
      length: number,
      position: number | null
    ): number => {
      fsProbe.requests.push(length);
      const capped = fsProbe.cap > 0 && length > fsProbe.cap ? fsProbe.cap : length;
      const read = actualReadSync(fd, buffer, offset, capped, position);
      fsProbe.bytesRead += read;
      return read;
    },
  };
});

const tempDirs: string[] = [];

afterEach(() => {
  for (const dir of tempDirs.splice(0)) {
    rmSync(dir, { recursive: true, force: true });
  }
  fsProbe.cap = 0;
  fsProbe.bytesRead = 0;
  fsProbe.requests.length = 0;
});

function tempPath(contents?: Buffer): string {
  const dir = mkdtempSync(join(tmpdir(), "atb-ts-short-read-"));
  tempDirs.push(dir);
  const path = join(dir, "bundle.atb");
  if (contents !== undefined) {
    writeFileSync(path, contents);
  }
  return path;
}

function savedBundle(payloadSize: number): { path: string; bundle: Bundle } {
  const path = tempPath();
  const bundle = new Bundle({ path });
  bundle.append("dev.session", { index: 0 });
  bundle.append("dev.session", { index: 1, payload: "x".repeat(payloadSize) });
  bundle.append("dev.session", { index: 2 });
  bundle.save();
  return { path, bundle };
}

function loadError(path: string, maxBytes: number): unknown {
  try {
    Bundle.load(path, { maxBytes });
  } catch (error) {
    return error;
  }
  return undefined;
}

describe("readChunksBounded", () => {
  it("continues after short reads until a 0-byte read", () => {
    const source = Buffer.from(
      "first record\nsecond record\nthird record\n",
      "utf8"
    );
    let position = 0;
    let calls = 0;
    const out = readChunksBounded((buffer, offset, length) => {
      calls += 1;
      if (position >= source.length) {
        return 0;
      }
      const take = Math.min(3, length, source.length - position);
      source.copy(buffer, offset, position, position + take);
      position += take;
      return take;
    }, source.length + 10);

    expect(out.equals(source)).toBe(true);
    expect(calls).toBeGreaterThan(1);
  }, 30_000);

  it("rejects oversized input after at most maxBytes + 1 bytes", () => {
    const source = Buffer.alloc(1024, 0x62);
    let served = 0;
    const out = readChunksBounded((buffer, offset, length) => {
      const take = Math.min(1, length, source.length - served);
      if (take === 0) {
        return 0;
      }
      source.copy(buffer, offset, served, served + take);
      served += take;
      return take;
    }, 64);

    expect(out.byteLength).toBe(65);
    expect(served).toBe(65);
  }, 30_000);

  it("stops at end of file without over-allocating the final chunk", () => {
    const source = Buffer.from("only one short record\n", "utf8");
    let position = 0;
    const out = readChunksBounded((buffer, offset, length) => {
      if (position >= source.length) {
        return 0;
      }
      const take = Math.min(5, length, source.length - position);
      source.copy(buffer, offset, position, position + take);
      position += take;
      return take;
    }, source.length * 4);

    expect(out.equals(source)).toBe(true);
  }, 30_000);
});

describe("Bundle.load with short reads", () => {
  // Each cap exercises a different part of the loop: 1 byte crosses every line
  // and record boundary, 7 bytes splits lines mid-token, and 64 KiB - 1 crosses
  // the internal 64 KiB read-chunk boundary. The 1- and 7-byte payloads stay
  // well under the chunk size so those cases finish quickly on slow CI hosts.
  const cases = [
    { cap: 1, payloadSize: 8 * 1024, crossesChunkBoundary: false },
    { cap: 7, payloadSize: 16 * 1024, crossesChunkBoundary: false },
    { cap: 64 * 1024 - 1, payloadSize: 80 * 1024, crossesChunkBoundary: true },
  ];

  for (const { cap, payloadSize, crossesChunkBoundary } of cases) {
    it(
      `loads and verifies the full bundle when reads are capped at ${cap} bytes`,
      () => {
        const { path, bundle } = savedBundle(payloadSize);
        const expected = readFileSync(path);
        if (crossesChunkBoundary) {
          expect(expected.byteLength).toBeGreaterThan(64 * 1024);
        } else {
          // This case is about short reads, not the chunk boundary.
          expect(expected.byteLength).toBeLessThan(64 * 1024);
        }

        fsProbe.cap = cap;
        // The exact byte length leaves the final line split across reads and
        // proves the configured bound is inclusive.
        const loaded = Bundle.load(path, { maxBytes: expected.byteLength });

        expect(loaded.length).toBe(bundle.length);
        expect(() => loaded.verify()).not.toThrow();
        expect(loaded.records.at(-1)?.hash).toBe(bundle.records.at(-1)?.hash);
        expect(loaded.records.at(-1)?.event.type).toBe("dev.session");
        expect(loaded.records.at(-1)?.event.data).toEqual({ index: 2 });
      },
      30_000
    );
  }

  it("rejects an oversized file after at most maxBytes + 1 bytes of short reads", () => {
    const path = tempPath(Buffer.alloc(1024 * 1024, 0x61));

    fsProbe.cap = 7;
    const error = loadError(path, 64);

    expect(error).toBeInstanceOf(BundleResourceLimitError);
    expect((error as Error).message).toBe(
      "bundle exceeds maximum size of 64 bytes"
    );
    expect(fsProbe.bytesRead).toBe(65);
    expect(Math.max(...fsProbe.requests)).toBeLessThanOrEqual(65);
  }, 30_000);
});
