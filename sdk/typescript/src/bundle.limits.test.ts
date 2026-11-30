import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Bundle, BundleResourceLimitError } from "./bundle.js";

const fsProbe = vi.hoisted(() => ({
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
      const read = actualReadSync(fd, buffer, offset, length, position);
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
  fsProbe.bytesRead = 0;
  fsProbe.requests.length = 0;
});

function tempBundlePath(byteLength: number): string {
  const dir = mkdtempSync(join(tmpdir(), "atb-ts-limits-"));
  tempDirs.push(dir);
  const path = join(dir, "bundle.atb");
  writeFileSync(path, Buffer.alloc(byteLength, 0x61));
  return path;
}

function loadError(path: string, maxBytes: number): unknown {
  try {
    Bundle.load(path, { maxBytes });
  } catch (error) {
    return error;
  }
  return undefined;
}

describe("Bundle.load bounded reads", () => {
  it("rejects oversized input while streaming", () => {
    const path = tempBundlePath(1024 * 1024);

    const error = loadError(path, 64);

    expect(error).toBeInstanceOf(BundleResourceLimitError);
    expect((error as Error).message).toBe(
      "bundle exceeds maximum size of 64 bytes"
    );
    expect(fsProbe.requests).toEqual([65]);
    expect(fsProbe.bytesRead).toBe(65);
  });

  it("does not allocate the full file before rejecting", () => {
    const fileSize = 8 * 1024 * 1024;
    const path = tempBundlePath(fileSize);

    const error = loadError(path, 64);

    expect(error).toBeInstanceOf(BundleResourceLimitError);
    expect(fsProbe.bytesRead).toBeLessThanOrEqual(65);
    expect(fsProbe.bytesRead).toBeLessThan(fileSize);
    expect(Math.max(...fsProbe.requests)).toBeLessThanOrEqual(65);
  });
});
