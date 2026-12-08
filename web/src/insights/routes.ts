import type { RouteRecordRaw } from "vue-router";

const habits = () => import("./HabitsPage.vue");
const taste = () => import("./TastePage.vue");
const discoveries = () => import("./DiscoveriesPage.vue");
const recap = () => import("./RecapPage.vue");

export const insightRoutes: RouteRecordRaw[] = [
  { path: "/habits", name: "habits", component: habits },
  {
    path: "/habits/:list(parts-of-day|sessions)",
    name: "habits-list",
    component: habits,
  },
  { path: "/all", redirect: { name: "habits" } },
  { path: "/sessions", redirect: { name: "habits" } },
  { path: "/taste", name: "taste", component: taste },
  {
    path: "/taste/:list(genres|release-years)",
    name: "taste-list",
    component: taste,
  },
  { path: "/discoveries", name: "discoveries", component: discoveries },
  {
    path: "/discoveries/:list(new-artists|new-songs|comebacks|hooked)",
    name: "discoveries-list",
    component: discoveries,
  },
  {
    path: "/discoveries/known-artists",
    redirect: (to) => ({
      name: "discoveries-list",
      params: { list: "new-songs" },
      query: { ...to.query, tab: "known" },
    }),
  },
  {
    path: "/discoveries/on-repeat",
    redirect: { name: "discoveries-list", params: { list: "hooked" } },
  },
  { path: "/recap", name: "recap", component: recap },
  {
    path: "/recap/:list(changes|discoveries|hooked)",
    name: "recap-list",
    component: recap,
  },
];
