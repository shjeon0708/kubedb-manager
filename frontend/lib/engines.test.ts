import { expect, it } from "vitest";
import { ENGINES, engineOf } from "./engines";
import { parseQuantity } from "./format";

it("keeps presets inside the limits of their engine", () => {
  for (const e of Object.values(ENGINES)) {
    for (const p of e.presets) {
      expect(e.counts, `${e.label} ${p.id}`).toContain(p.instances);
      expect(parseQuantity(p.mem), `${e.label} ${p.id}`).toBeGreaterThanOrEqual(parseQuantity(e.minMemory ?? "0"));
      expect(parseQuantity(p.storage), `${e.label} ${p.id}`).toBeGreaterThanOrEqual(parseQuantity(e.minStorage));
    }
  }
});

it("falls back to PostgreSQL for an unknown engine", () => {
  expect(engineOf({ engine: "mysql" }).label).toBe("MySQL");
  expect(engineOf({ engine: "other" }).label).toBe("PostgreSQL");
});
