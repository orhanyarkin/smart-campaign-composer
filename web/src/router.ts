import { createRouter, createWebHistory } from 'vue-router'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/',
      name: 'new-campaign',
      component: () => import('./views/CampaignView.vue'),
    },
    {
      path: '/kampanya/:id',
      name: 'campaign',
      component: () => import('./views/CampaignView.vue'),
      props: true,
    },
    {
      path: '/durum',
      name: 'status',
      component: () => import('./views/StatusView.vue'),
    },
  ],
})
