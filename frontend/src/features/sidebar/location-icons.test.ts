import FolderIcon from "lucide-react/icons/folder";
import LayersIcon from "lucide-react/icons/layers";
import RocketIcon from "lucide-react/icons/rocket";
import { describe, expect, it } from "vitest";
import {
  isLocationColor,
  LOCATION_COLORS,
  LOCATION_ICONS,
  locationColorClass,
  locationIcon,
} from "./location-icons";

describe("locationIcon", () => {
  it("maps a known name", () => {
    expect(locationIcon("rocket", LayersIcon)).toBe(RocketIcon);
  });
  it.each([[""], [null], [undefined], ["no-such-icon"]])("falls back for %j", (name) => {
    expect(locationIcon(name, LayersIcon)).toBe(LayersIcon);
  });
  it("offers only names the server accepts", () => {
    for (const name of LOCATION_ICONS.keys()) expect(name).toMatch(/^[a-z0-9-]{1,48}$/);
    expect(LOCATION_ICONS.get("folder")).toBe(FolderIcon);
  });
});

describe("location colors", () => {
  it("has a class for every palette color", () => {
    for (const c of LOCATION_COLORS) {
      expect(isLocationColor(c)).toBe(true);
      expect(locationColorClass(c)).toContain(`text-${c}-`);
    }
  });
  it.each([[""], [null], ["purple"], ["toString"]])("no class for %j", (c) => {
    expect(isLocationColor(c)).toBe(false);
    expect(locationColorClass(c)).toBe("");
  });
});
