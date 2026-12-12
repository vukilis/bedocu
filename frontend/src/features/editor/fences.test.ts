import { describe, expect, it } from "vitest";
import { copyText, isStep, parseFenceInfo, shellLabel, stripConsole } from "./fences";

describe("parseFenceInfo", () => {
  it.each([
    ["", "", {}, []],
    ["bash", "bash", {}, []],
    ["Bash os=linux", "bash", { os: "linux" }, []],
    ["  sh   os=macOS  nostep ", "sh", { os: "macOS" }, ["nostep"]],
    ["console OS=windows NoStep extra", "console", { os: "windows" }, ["nostep", "extra"]],
    ["js {1,3}", "js", {}, ["{1,3}"]],
    ["bash =x", "bash", {}, ["=x"]],
  ])("%j", (info, lang, attrs, flags) => {
    const p = parseFenceInfo(info);
    expect(p.lang).toBe(lang);
    expect(p.attrs).toEqual(attrs);
    expect([...p.flags]).toEqual(flags);
  });
});

describe("shellLabel / isStep", () => {
  it.each([
    ["bash", "bash"],
    ["bash os=linux", "Linux · bash"],
    ["zsh os=macos", "macOS · zsh"],
    ["powershell os=Windows", "Windows · powershell"],
    ["sh os=freebsd", "freebsd · sh"],
  ])("%j → %j", (info, want) => {
    expect(shellLabel(parseFenceInfo(info))).toBe(want);
  });

  it("nostep opts out of numbering", () => {
    expect(isStep(parseFenceInfo("bash os=linux"))).toBe(true);
    expect(isStep(parseFenceInfo("bash nostep"))).toBe(false);
  });
});

describe("stripConsole", () => {
  it.each([
    ["prompts and output", "$ ls -la\ntotal 0\n# apt update\nHit:1 ...\n", "ls -la\napt update"],
    ["no prompts: unchanged", "make build\nmake test\n", "make build\nmake test"],
    [
      "continuation lines",
      "$ docker run \\\n  -p 80:80 nginx\nok\n",
      "docker run \\\n  -p 80:80 nginx",
    ],
    ["bare prompts and $VAR output", "$\n$ echo $HOME\n$HOME\n", "echo $HOME"],
    ["indented prompt", "  $ whoami\nroot", "whoami"],
  ])("%s", (_name, code, want) => {
    expect(stripConsole(code)).toBe(want);
  });

  it("is used only for transcripts", () => {
    expect(copyText("console", "$ ls\nfile\n")).toBe("ls");
    expect(copyText("terminal", "$ ls\nfile\n")).toBe("ls");
    expect(copyText("bash", "# comment\nls\n")).toBe("# comment\nls");
  });
});
