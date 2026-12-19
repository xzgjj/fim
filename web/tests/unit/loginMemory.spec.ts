import { beforeEach, describe, expect, it } from "vitest";

import {
  LOGIN_MEMORY_KEY,
  forgetLogin,
  readSavedLogins,
  rememberLogin
} from "@/utils/loginMemory";

describe("loginMemory 登录账号密码记忆", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("空值与损坏 JSON 回退为空列表", () => {
    expect(readSavedLogins()).toEqual([]);
    localStorage.setItem(LOGIN_MEMORY_KEY, "{oops");
    expect(readSavedLogins()).toEqual([]);
    localStorage.setItem(LOGIN_MEMORY_KEY, JSON.stringify({ account: "a" }));
    expect(readSavedLogins()).toEqual([]);
  });

  it("逐项校验并丢弃缺少账号或密码的条目", () => {
    localStorage.setItem(
      LOGIN_MEMORY_KEY,
      JSON.stringify([
        { account: "sanjin_home", password: "pw", nickname: "三金", updatedAt: 1 },
        { account: "", password: "pw" },
        { account: "x", password: "" },
        { account: "x" },
        null,
        { account: "sanjin_home", password: "dup" }
      ])
    );
    expect(readSavedLogins()).toEqual([
      { account: "sanjin_home", password: "pw", nickname: "三金", updatedAt: 1 }
    ]);
  });

  it("记住账号重复登录时更新密码并置顶，最多保留 10 个", () => {
    for (let i = 0; i < 12; i += 1) rememberLogin(`acc_${i}`, `pw_${i}`);
    expect(readSavedLogins()).toHaveLength(10);
    expect(readSavedLogins()[0]?.account).toBe("acc_11");
    expect(readSavedLogins().some((item) => item.account === "acc_0")).toBe(false);

    rememberLogin("acc_11", "new_pw", "新昵称");
    const list = readSavedLogins();
    expect(list).toHaveLength(10);
    expect(list[0]).toMatchObject({ account: "acc_11", password: "new_pw", nickname: "新昵称" });
    expect(list.filter((item) => item.account === "acc_11")).toHaveLength(1);
  });

  it("忘记账号后可从本地移除", () => {
    rememberLogin("sanjin_home", "Passw0rd123", "三金");
    rememberLogin("m4bmxsr1isf672", "Passw0rd123", "月影");
    const left = forgetLogin("sanjin_home");
    expect(left.map((item) => item.account)).toEqual(["m4bmxsr1isf672"]);
    expect(readSavedLogins()).toEqual(left);
    forgetLogin("m4bmxsr1isf672");
    expect(localStorage.getItem(LOGIN_MEMORY_KEY)).toBeNull();
  });

  it("空白账号或空密码不写入", () => {
    rememberLogin("   ", "pw");
    rememberLogin("acc", "");
    expect(readSavedLogins()).toEqual([]);
  });
});