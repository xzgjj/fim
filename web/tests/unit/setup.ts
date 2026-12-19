import { config } from "@vue/test-utils";

import { $t, resetLocaleForTests } from "@/i18n/locales";

config.global.mocks.$t = $t;

// Every unit test starts from the default Chinese locale; tests covering
// language switching explicitly call setLocale and restore afterwards.
beforeEach(() => {
  resetLocaleForTests();
});