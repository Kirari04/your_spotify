import { createRouter, createWebHistory } from "vue-router";

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: "/", redirect: "/history" },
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
    { path: "/:pathMatch(.*)*", component: () => import("./NotFound.vue") },
  ],
  scrollBehavior(to, from, savedPosition) {
    return savedPosition ?? (to.path !== from.path ? { top: 0 } : undefined);
  },
});
