import { createRouter, createWebHistory } from "vue-router";

import { insightRoutes } from "./insights/routes";

const importsPath = "/settings/imports";

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: "/", redirect: { name: "login" } },
    {
      path: "/overview",
      name: "overview",
      component: () => import("./statistics/OverviewPage.vue"),
    },
    ...insightRoutes,
    {
      path: "/top",
      redirect: { name: "stats-top", params: { kind: "songs" } },
    },
    {
      path: "/top/:kind(songs|artists|albums)",
      name: "stats-top",
      component: () => import("./statistics/TopPage.vue"),
    },
    {
      path: "/:item(song|artist|album)/:id",
      name: "stats-item",
      component: () => import("./statistics/ItemPage.vue"),
    },
    {
      path: "/share/:token",
      component: () => import("./statistics/SharedStatistics.vue"),
      meta: { sharedStatistics: true },
      props: (route) => ({ token: route.params.token }),
      children: [
        {
          path: "",
          name: "share-overview",
          component: () => import("./statistics/OverviewPage.vue"),
        },
        {
          path: "top",
          redirect: (route) => ({
            name: "share-top",
            params: { token: route.params.token, kind: "songs" },
          }),
        },
        {
          path: "top/:kind(songs|artists|albums)",
          name: "share-top",
          component: () => import("./statistics/TopPage.vue"),
        },
        {
          path: ":item(song|artist|album)/:id",
          name: "share-item",
          component: () => import("./statistics/ItemPage.vue"),
        },
      ],
    },
    {
      path: "/collaborative/affinity",
      name: "stats-affinity",
      component: () => import("./statistics/AffinityPage.vue"),
    },
    {
      path: "/collaborative/top/:kind(songs|artists|albums)/:mode(minima|average)",
      name: "stats-affinity-top",
      component: () => import("./statistics/AffinityPage.vue"),
    },
    {
      path: "/history",
      name: "history",
      component: () => import("./history/HistoryPage.vue"),
    },
    {
      path: "/story",
      name: "story",
      component: () => import("./insights/StoryPage.vue"),
    },
    {
      path: "/on-this-day",
      name: "on-this-day",
      component: () => import("./insights/OnThisDayPage.vue"),
    },
    {
      path: "/login",
      name: "login",
      component: () => import("./LoginPage.vue"),
      beforeEnter: (_to, from) => {
        if (from.name === "settings" && from.params.tab === "imports") {
          rememberImports();
        }
      },
    },
    {
      path: "/registrations-disabled",
      name: "registrations-disabled",
      component: () => import("./LoginPage.vue"),
      props: { registrationsClosed: true },
    },
    { path: "/settings", redirect: "/settings/account" },
    {
      path: "/settings/:tab(account|statistics|imports|admin|spotify-api)",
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

export function rememberImports() {
  sessionStorage.setItem(returnKey, importsPath);
}

export function takeHistoryReturn() {
  const path = sessionStorage.getItem(returnKey);
  sessionStorage.removeItem(returnKey);
  return path && (path === importsPath || historyPath.test(path))
    ? path
    : "/history";
}
