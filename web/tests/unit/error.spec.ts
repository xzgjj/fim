import { ApiError, errorCodeOf, errorMessage, ErrorCode, isApiError } from "@/utils/error";

describe("error mapping", () => {
  it("maps specified codes to user copy", () => {
    expect(errorMessage(ErrorCode.RATE_LIMITED)).toBe("操作过于频繁");
    expect(errorMessage(ErrorCode.RECALL_EXPIRED)).toBe("超过可撤回时间");
    expect(errorMessage(ErrorCode.FORBIDDEN)).toBe("无权限执行该操作");
  });

  it("uses fallback then generic text for unknown codes", () => {
    expect(errorMessage(99999, "服务器说不行")).toBe("服务器说不行");
    expect(errorMessage(99999)).toBe("操作失败");
  });

  it("wraps business errors", () => {
    const err = new ApiError(ErrorCode.RATE_LIMITED);
    expect(isApiError(err)).toBe(true);
    expect(errorCodeOf(err)).toBe(ErrorCode.RATE_LIMITED);
    expect(err.message).toBe("操作过于频繁");
    expect(errorCodeOf(new Error("x"))).toBeUndefined();
  });
});