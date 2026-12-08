import "@fontsource-variable/bricolage-grotesque";
import "@fontsource/geist-mono/400.css";
import "@fontsource/geist-mono/500.css";
import "./styles.css";
import "./theme";
import { VueQueryPlugin } from "@tanstack/vue-query";
import { createApp } from "vue";

import { queryClient } from "./api";
import App from "./App.vue";
import { router } from "./router";

createApp(App).use(router).use(VueQueryPlugin, { queryClient }).mount("#app");
