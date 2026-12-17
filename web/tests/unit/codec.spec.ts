import { decodeFrame, encodeFrame, FrameDecodeError } from "@/realtime/codec";
import { Cmd, RESPONSE_CMD } from "@/realtime/frames";

describe("codec", () => {
  it("round-trips the frozen frame envelope fields", () => {
    const raw = encodeFrame({ cmd: Cmd.msgSend, reqId: "req-1", ts: 1766000000010, data: { clientMsgId: "c1" } });
    const decoded = decodeFrame(raw);
    expect(decoded).toEqual({
      cmd: "msg.send",
      reqId: "req-1",
      ts: 1766000000010,
      data: { clientMsgId: "c1" }
    });
  });

  it("matches the Go wsproto field names (sample fixture)", () => {
    const goSample = '{"cmd":"msg.ack","reqId":"req-1","ts":1766000000010,"data":{"messageId":1}}';
    const decoded = decodeFrame(goSample);
    expect(decoded.cmd).toBe("msg.ack");
    expect(decoded.reqId).toBe("req-1");
    expect(decoded.ts).toBe(1766000000010);
    expect(decodeFrame(JSON.stringify({ ...decoded, sid: 7 })).sid).toBe(7);
  });

  it.each([
    ["non-string payload", { data: 1 }],
    ["invalid JSON", "{"],
    ["non-object JSON", "[]"],
    ["missing cmd", '{"ts":1}'],
    ["empty cmd", '{"cmd":"","ts":1}'],
    ["missing ts", '{"cmd":"ping"}']
  ])("rejects malformed payload: %s", (_name, payload) => {
    expect(() => decodeFrame(payload)).toThrow(FrameDecodeError);
  });

  it("freezes outbound-to-response command mapping", () => {
    expect(RESPONSE_CMD[Cmd.msgSend]).toBe("msg.ack");
    expect(RESPONSE_CMD[Cmd.msgRecall]).toBe("msg.recall");
    expect(RESPONSE_CMD[Cmd.msgRead]).toBe("msg.read");
    expect(RESPONSE_CMD[Cmd.convPin]).toBe("conv.update");
    expect(RESPONSE_CMD[Cmd.msgSync]).toBeUndefined();
  });
});