import { ref, shallowRef } from "vue";
import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalized,
} from "vue-router";

import { legacySettingsTarget } from "./admin/sections";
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
      path: "/reset-password",
      name: "reset-password",
      component: () => import("./ResetPasswordPage.vue"),
      // Opens with or without a session. The token is in the URL fragment.
      meta: { standalone: true },
    },
    {
      path: "/registrations-disabled",
      name: "registrations-disabled",
      component: () => import("./LoginPage.vue"),
      props: { registrationsClosed: true },
    },
    {
      path: "/settings",
      redirect: (to) => ({
        path:
          legacySettingsTarget(undefined, to.hash, to.query) ??
          "/settings/account",
        query: {},
        hash: "",
      }),
    },
    // Instance settings moved from Settings to the admin panel.
    {
      path: "/settings/:tab(admin|spotify-api|spotify-usage|maintenance|users)",
      redirect: (to) => ({
        path:
          legacySettingsTarget(String(to.params.tab), to.hash, to.query) ??
          "/admin",
        query: {},
        hash: "",
      }),
    },
    {
      path: "/settings/:tab(account|statistics|imports)",
      name: "settings",
      component: () => import("./settings/SettingsPage.vue"),
      beforeEnter: (to) => {
        const target = to.hash
          ? legacySettingsTarget(String(to.params.tab), to.hash)
          : undefined;
        if (target?.startsWith("/admin/"))
          return { path: target, query: {}, hash: "" };
      },
    },
    { path: "/admin", redirect: "/admin/overview" },
    {
      path: "/admin/:section(overview|users|spotify|data|features)",
      name: "admin",
      component: () => import("./admin/AdminPage.vue"),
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

export const loadingRoute = shallowRef<RouteLocationNormalized>();
export const failedRoute = ref("");

router.beforeEach((to) => {
  failedRoute.value = "";
  loadingRoute.value = to;
});
router.afterEach((to) => {
  if (loadingRoute.value === to) loadingRoute.value = undefined;
});
router.onError((_error, to) => {
  if (loadingRoute.value !== to) return;
  loadingRoute.value = undefined;
  failedRoute.value = to.fullPath;
});

export function retryRoute() {
  const path = failedRoute.value;
  // Reload the document so the browser can fetch a failed module again.
  if (path) window.location.assign(window.location.origin + path);
}

const returnKey = "yourspotify-return";
function returnRoute(path: string) {
  if (!path.startsWith("/") || path.startsWith("//") || path.includes("\\"))
    return;
  const parsed = new URL(path, window.location.origin);
  if (
    parsed.origin !== window.location.origin ||
    parsed.pathname !== path.split(/[?#]/, 1)[0]
  )
    return;
  const resolved = router.resolve(path);
  if (
    !resolved.name ||
    resolved.meta.sharedStatistics ||
    resolved.meta.standalone ||
    ["login", "not-found", "registrations-disabled"].includes(
      String(resolved.name),
    )
  )
    return;
  return resolved.fullPath;
}

export function rememberReturn(path: string) {
  const saved = returnRoute(path);
  if (saved) sessionStorage.setItem(returnKey, saved);
}

export function rememberImports() {
  sessionStorage.setItem(returnKey, importsPath);
}

export function takeReturn() {
  const path = sessionStorage.getItem(returnKey);
  sessionStorage.removeItem(returnKey);
  return (path && returnRoute(path)) || "/history";
}
