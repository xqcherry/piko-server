import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync, existsSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { once } from 'node:events'

test('local setup, directory picker, settings, removal and logout', async ({ page }, info) => {
  const base = mkdtempSync(join(tmpdir(), 'piko-web-'))
  const videos = join(base, '测试 视频')
  mkdirSync(videos)
  writeFileSync(join(videos, 'example.txt'), 'keep')
  const server = spawn('../out/piko-server', ['-data', join(base, 'data'), '-port', '0', '-no-browser'])
  try {
    const [buf] = await once(server.stderr, 'data')
    const url = buf.toString().match(/http:\/\/127\.0\.0\.1:\d+/)?.[0]
    expect(url).toBeTruthy()
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto(url)
    await expect(page.getByRole('heading', { name: '设置管理密码' })).toBeVisible()
    await page.screenshot({ path: info.outputPath('setup.png') })
    await page.getByPlaceholder('至少 10 个字符').fill('web-test-admin')
    await page.getByPlaceholder('再次输入管理密码').fill('web-test-admin')
    await page.getByRole('button', { name: '创建并进入' }).click()
    const add = page.getByRole('button', { name: '添加目录', exact: true })
    await add.click()
    await page.getByLabel('共享路径').fill(base)
    await page.getByLabel('打开目录').click()
    await page.getByRole('button', { name: '测试 视频' }).click()
    await expect(page.getByLabel('共享路径')).toHaveValue(videos)
    await page.getByRole('button', { name: '添加此目录' }).click()
    await expect(page.getByRole('heading', { name: '测试 视频' })).toBeVisible()
    await page.reload()
    await expect(page.getByText('服务运行中')).toBeVisible()
    await page.screenshot({ path: info.outputPath('home.png') })
    await page.getByRole('button', { name: '扫描任务' }).click()
    await expect(page.getByText('已就绪')).toBeVisible({ timeout: 10000 })
    await page.getByLabel('重新扫描 测试 视频').click()
    await expect(page.getByText('已加入扫描队列')).toBeVisible()
    await page.getByRole('button', { name: '概览' }).click()
    await page.setViewportSize({ width: 390, height: 844 })
    await page.screenshot({ path: info.outputPath('mobile.png') })
    expect(await page.evaluate(() => document.body.scrollWidth)).toBeLessThanOrEqual(390)
    await page.getByRole('button', { name: '设置', exact: true }).click()
    await page.getByLabel('手机连接地址').selectOption('127.0.0.1')
    const port = new URL(url).port
    await page
      .getByLabel('手机连接端口')
      .fill(String(Number(port) > 50000 ? Number(port) - 1 : Number(port) + 1))
    await page.getByLabel('服务器名称').fill('卧室电脑')
    await page.getByRole('button', { name: '保存设置' }).click()
    await expect(page.getByText('设置已保存')).toBeVisible()
    await page.reload()
    await page.getByRole('button', { name: '连接手机' }).click()
    await expect(page.getByAltText('手机配对二维码')).toBeVisible()
    await page.getByText('手动连接信息').click()
    await expect(page.locator('.pair-key')).toHaveText(/\d{4} \d{4}/)
    const [address, fingerprint] = await page.locator('.pair code').allTextContents()
    expect(fingerprint).toMatch(/^[\da-f]{64}$/)
    const code = (await page.locator('.pair-key').innerText()).replace(' ', '')
    const resp = await page.request.post(address + '/api/v1/pair', {
      ignoreHTTPSErrors: true,
      data: { deviceName: '浏览器测试手机', code },
    })
    expect(resp.status()).toBe(201)
    await expect(page.getByAltText('手机配对二维码')).not.toBeVisible()
    await page.getByRole('button', { name: '设备管理' }).click()
    await expect(page.getByText('浏览器测试手机', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: '撤销授权' }).click()
    await page.getByRole('dialog').getByRole('button', { name: '撤销授权' }).click()
    await expect(page.getByText('还没有设备')).toBeVisible()
    await page.getByRole('button', { name: '设置', exact: true }).click()
    await expect(page.getByLabel('服务器名称')).toHaveValue('卧室电脑')
    await page.getByRole('button', { name: '共享目录', exact: true }).click()
    await page.getByLabel('移除 测试 视频').click()
    await page.getByRole('button', { name: '移除共享' }).click()
    await expect(page.getByText('还没有共享目录')).toBeVisible()
    expect(existsSync(join(videos, 'example.txt'))).toBeTruthy()
    await page.getByLabel('退出登录').click()
    await expect(page.getByRole('heading', { name: '登录管理台' })).toBeVisible()
    expect(errors).toEqual([])
  } finally {
    if (server.exitCode === null && server.pid) {
      const exit = once(server, 'exit')
      server.kill()
      await exit
    }
    rmSync(base, { recursive: true, force: true })
  }
})
