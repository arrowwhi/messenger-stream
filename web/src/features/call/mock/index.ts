// Подставной звонок для витрины /__ui/call и тестов. Импортируется только динамически
// со страницы витрины (import('@/features/call/mock')) — в прод-сборку не попадает.
export { MockCallController, type MockCallOptions } from './MockCallController'
export { MockIncomingCallController } from './MockIncomingCallController'
export { createFakeScreen, type FakeScreen } from './fakeScreen'
export {
  DEFAULT_SCENARIO_ID,
  SCENARIOS,
  type CallScenario,
  type ScenarioRole,
  type ScenarioSurface,
} from './scenarios'
