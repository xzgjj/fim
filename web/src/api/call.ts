import { http } from "./http";
import type { IceConfig } from "@/types";

/** REST client for `GET /call/ice` (short-lived TURN credentials, spec4-2). */
export const callApi = {
  ice(): Promise<IceConfig> {
    return http.get<IceConfig>("/call/ice");
  }
};