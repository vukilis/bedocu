import { describe, expect, it } from "vitest";
import { redirectUriLines, redirectUriProblem } from "./oauth-app-form";

describe("redirectUriLines", () => {
  it("drops blanks and repeats", () => {
    expect(
      redirectUriLines(" https://a.example/cb \n\n https://a.example/cb\nhttp://localhost/"),
    ).toEqual(["https://a.example/cb", "http://localhost/"]);
    expect(redirectUriLines(" \n")).toEqual([]);
  });
});

describe("redirectUriProblem", () => {
  it.each([
    "https://app.example.com/cb?x=1",
    "http://localhost:3000/cb",
    "http://127.0.0.1/cb",
    "http://[::1]:3000/cb",
  ])("accepts %s", (uri) => {
    expect(redirectUriProblem([uri])).toBeNull();
  });
  it.each([
    ["app.example.com/cb", "full address"],
    ["http://app.example.com/cb", "https://"],
    ["http://localhost.example.com/cb", "https://"],
    ["myapp://cb", "https://"],
    ["javascript:alert(1)", "https://"],
    ["https://app.example.com/#x", "fragment"],
    ["https://me:pw@app.example.com/", "username"],
  ])("refuses %s", (uri, reason) => {
    expect(redirectUriProblem(["https://ok.example.com", uri])).toContain(reason);
  });
  it("limits the number", () => {
    const many = Array.from({ length: 11 }, (_, i) => `https://a.example/${i}`);
    expect(redirectUriProblem(many)).toContain("10");
    expect(redirectUriProblem(many.slice(1))).toBeNull();
  });
});
