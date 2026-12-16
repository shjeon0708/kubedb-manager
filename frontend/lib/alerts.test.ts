import { describe, expect, it } from "vitest";
import { describeRule, formatMinutes } from "./alerts";
import type { AlertMetric } from "./types";

const disk = { label: "Disk usage", unit: "%" } as AlertMetric;
const status = { label: "Database status", unit: "", options: [{ value: 5, label: "Failed" }] } as AlertMetric;

describe("alerts", () => {
  it("describes rules as sentences", () => {
    expect(describeRule({ operator: ">", threshold: 80, forMinutes: 5 }, disk)).toBe("Disk usage is above 80% for 5 minutes");
    expect(describeRule({ operator: ">=", threshold: 5, forMinutes: 0 }, status)).toBe("Database status is Failed");
  });
  it("formats minutes", () => {
    expect([1, 45, 60, 240, 1440, 0].map(formatMinutes)).toEqual(["1 minute", "45 minutes", "1 hour", "4 hours", "1 day", "0 minutes"]);
  });
});
