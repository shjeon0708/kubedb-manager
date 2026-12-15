import { describe, expect, it } from "vitest";
import { formatBytes, formatCores, parseQuantity, timeAgo } from "./format";

describe("formatBytes", () => {
  it("uses binary units", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1536)).toBe("1.5 KiB");
    expect(formatBytes(50 * 1024 ** 3)).toBe("50.0 GiB");
    expect(formatBytes(undefined)).toBe("—");
  });
});

describe("parseQuantity", () => {
  it("parses Kubernetes quantities", () => {
    expect(parseQuantity("500m")).toBeCloseTo(0.5);
    expect(parseQuantity("2")).toBe(2);
    expect(parseQuantity("4Gi")).toBe(4 * 1024 ** 3);
    expect(parseQuantity("1G")).toBe(1e9);
    expect(parseQuantity("bogus")).toBe(0);
  });
});

describe("formatCores", () => {
  it("shows millicores under one core", () => {
    expect(formatCores(0.25)).toBe("250m");
    expect(formatCores(2)).toBe("2 cores");
    expect(formatCores(1.5)).toBe("1.5 cores");
  });
});

describe("timeAgo", () => {
  it("picks the largest sensible unit", () => {
    const now = Date.parse("2026-01-10T00:00:00Z");
    expect(timeAgo("2026-01-09T23:59:30Z", now)).toBe("30s ago");
    expect(timeAgo("2026-01-09T23:00:00Z", now)).toBe("1h ago");
    expect(timeAgo("2026-01-05T00:00:00Z", now)).toBe("5d ago");
    expect(timeAgo("0001-01-01T00:00:00Z", now)).toBe("—");
  });
});
