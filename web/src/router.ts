import { createRouter, createWebHistory, type RouteRecordRaw } from "vue-router";

const routes: RouteRecordRaw[] = [
  {
    path: "/",
    name: "handwriting",
    component: () => import("./modules/handwriting/HandwritingPage.vue"),
  },
  {
    path: "/word-editor",
    name: "word-editor",
    component: () => import("./modules/word-editor/WordEditorPage.vue"),
  },
  {
    path: "/:pathMatch(.*)*",
    redirect: "/",
  },
];

export const router = createRouter({
  history: createWebHistory(),
  routes,
});

export default router;
