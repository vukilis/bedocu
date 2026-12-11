import { describe, expect, it } from "vitest";
import { type LocationParts, locationLabel, locationSegments } from "./location-label";

describe("locationLabel", () => {
  it.each<[LocationParts, string]>([
    [{ projectName: "Docs" }, "Docs"],
    [{ projectName: "Docs", collectionName: "", folder: "" }, "Docs"],
    [{ projectName: "Docs", collectionName: null, folder: "" }, "Docs"],
    [{ projectName: "Docs", collectionName: "Guide", folder: "" }, "Docs / Guide"],
    [{ projectName: "Docs", collectionName: "Guide", folder: "api" }, "Docs / Guide / api"],
    [{ projectName: "Docs", collectionName: "Guide", folder: "api/v2" }, "Docs / Guide / api / v2"],
    [{ collectionName: "Guide", folder: "api" }, "Guide / api"],
    [{}, ""],
  ])("%o → %s", (parts, want) => {
    expect(locationLabel(parts)).toBe(want);
  });

  it("takes a separator", () => {
    expect(locationLabel({ projectName: "A", collectionName: "B", folder: "c" }, " › ")).toBe(
      "A › B › c",
    );
  });

  it("splits the folder into segments", () => {
    expect(locationSegments({ projectName: "A", collectionName: "B", folder: "x/y" })).toEqual([
      "A",
      "B",
      "x",
      "y",
    ]);
  });
});
