import { ApiError, errorCodeOf, errorMessage, ErrorCode, isApiError } from "@/utils/error";

describe("error mapping", () => {
  it("maps specified codes to user copy", () => {
    expect(errorMessage(ErrorCode.RATE_LIMITED)).toBe("操作过于频繁");
    expect(errorMessage(ErrorCode.RECALL_EXPIRED)).toBe("超过24小时不可撤回");
    expect(errorMessage(ErrorCode.FORBIDDEN)).toBe("无权限执行该操作");
    expect(errorMessage(ErrorCode.GROUP_PERMISSION_DENIED)).toBe("无权限执行该群操作");
    expect(errorMessage(ErrorCode.OWNER_CANNOT_LEAVE)).toBe("群主不能退出群聊，请先转让或解散群");
    expect(errorMessage(ErrorCode.CANNOT_OPERATE_OWNER)).toBe("不能操作群主");
    expect(errorMessage(ErrorCode.JOIN_REQUEST_NOT_FOUND)).toBe("入群申请不存在或已处理");
  });

  it("同账号同设备重复登录有专属文案", () => {
    expect(ErrorCode.SESSION_ALREADY_ACTIVE).toBe(30009);
    expect(errorMessage(30009)).toBe("该账号已在本设备登录，请先退出登录");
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