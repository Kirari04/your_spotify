import { createRouter, createWebHistory } from "vue-router";

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: "/", redirect: { name: "login" } },
    {
      path: "/history",
      name: "history",
      component: () => import("./history/HistoryPage.vue"),
    },
    {
      path: "/login",
      name: "login",
      component: () => import("./LoginPage.vue"),
    },
    {
      path: "/registrations-disabled",
      name: "registrations-disabled",
      component: () => import("./LoginPage.vue"),
      props: { registrationsClosed: true },
    },
    { path: "/settings", redirect: "/settings/account" },
    {
      path: "/settings/:tab(account|statistics|admin|spotify-api)",
      name: "settings",
      component: () => import("./settings/SettingsPage.vue"),
    },
    {
      path: "/:pathMatch(.*)*",
      name: "not-found",
      component: () => import("./NotFound.vue"),
    },
  ],
  scrollBehavior(to, from, savedPosition) {
    return savedPosition ?? (to.path !== from.path ? { top: 0 } : undefined);
  },
});

const returnKey = "yourspotify-return";
const historyPath = /^\/history\/?(?:[?#]|$)/i;

export function rememberHistory(path: string) {
  if (historyPath.test(path)) sessionStorage.setItem(returnKey, path);
}

export function takeHistoryReturn() {
  const path = sessionStorage.getItem(returnKey);
  sessionStorage.removeItem(returnKey);
  return path && historyPath.test(path) ? path : "/history";
}
