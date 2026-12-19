import { linkifyText } from "@/utils/linkify";

describe("linkifyText", () => {
  it("returns a single text segment when there is no URL", () => {
    expect(linkifyText("普通消息，没有链接")).toEqual([{ type: "text", text: "普通消息，没有链接" }]);
    expect(linkifyText("")).toEqual([]);
  });

  it("splits text around http and https URLs", () => {
    expect(linkifyText("看 https://example.com/a?b=1 和 http://foo.test/x")).toEqual([
      { type: "text", text: "看 " },
      { type: "link", text: "https://example.com/a?b=1", href: "https://example.com/a?b=1" },
      { type: "text", text: " 和 " },
      { type: "link", text: "http://foo.test/x", href: "http://foo.test/x" }
    ]);
  });

  it("strips trailing Chinese and English punctuation from links", () => {
    const segments = linkifyText("地址是https://example.com/path，请查收。");
    expect(segments[1]).toEqual({
      type: "link",
      text: "https://example.com/path",
      href: "https://example.com/path"
    });
    expect(segments[2]).toEqual({ type: "text", text: "，请查收。" });
    expect(linkifyText("(https://example.com/a).")[0]).toEqual({
      type: "text",
      text: "("
    });
    expect(linkifyText("(https://example.com/a).")[1]).toMatchObject({
      type: "link",
      href: "https://example.com/a"
    });
  });

  it("keeps balanced parentheses and rejects non-http schemes", () => {
    const wiki = linkifyText("https://example.com/Foo_(bar)");
    expect(wiki[0]).toMatchObject({ type: "link", href: "https://example.com/Foo_(bar)" });
    expect(linkifyText("javascript:alert(1) data:text/html,x")).toEqual([
      { type: "text", text: "javascript:alert(1) data:text/html,x" }
    ]);
  });

  it("does not link a bare scheme and normalizes the scheme case", () => {
    expect(linkifyText("https:// ")).toEqual([{ type: "text", text: "https:// " }]);
    expect(linkifyText("HTTPS://Example.COM/x")[0]).toMatchObject({
      type: "link",
      href: "https://Example.COM/x"
    });
  });
});