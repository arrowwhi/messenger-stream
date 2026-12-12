import { acceptCall, callControls, startDirectCall } from '../../fixtures/calls'
import { composer, expect, openDirectChat, sendMessage, test } from '../../fixtures/test'
import { expectAudioFlowing } from '../../fixtures/webrtc'

test.describe('показ экрана', () => {
  test('показ экрана виден собеседнику', async ({ app }) => {
    const anna = await app.as('anna')
    const boris = await app.as('boris')
    const chatId = await openDirectChat(anna.page, boris.user)
    // Пустой личный чат собеседнику по ссылке не открывается (дефект D1) — сначала пишем.
    await sendMessage(anna.page, app.unique('Покажу экран'))
    await boris.page.goto(`/chats/${chatId}`)
    await expect(composer(boris.page)).toBeVisible()
    await startDirectCall(anna.page, boris.user.name)
    await acceptCall(boris.page, anna.user.name)
    await expectAudioFlowing(anna.page, 1)

    // getDisplayMedia без системного выбора: --auto-select-desktop-capture-source
    // и --use-fake-ui-for-media-stream (playwright.config.ts).
    const share = callControls(anna.page).getByRole('button', { name: 'Показ экрана' })
    await share.click()
    await expect(share).toHaveAttribute('aria-pressed', 'true')
    await expect(boris.page.getByRole('img', { name: 'Показывает экран' }).first()).toBeVisible()
    // У собеседника идёт видео: принятые кадры растут.
    await expect
      .poll(
        () =>
          boris.page.evaluate(async () => {
            let frames = 0
            for (const pc of (window as unknown as { __pcs: RTCPeerConnection[] }).__pcs) {
              if (pc.connectionState === 'closed') continue
              ;(await pc.getStats()).forEach((s: Record<string, unknown>) => {
                if (s.type === 'inbound-rtp' && s.kind === 'video')
                  frames += Number(s.framesDecoded ?? 0)
              })
            }
            return frames
          }),
        { timeout: 20_000 },
      )
      .toBeGreaterThan(5)

    await share.click()
    await expect(share).toHaveAttribute('aria-pressed', 'false')
    await expect(boris.page.getByRole('img', { name: 'Показывает экран' })).toHaveCount(0)
    await callControls(anna.page).getByRole('button', { name: 'Завершить' }).click()
  })
})
