<script setup lang="ts">
import { ref } from 'vue'
import BrandMark from './BrandMark.vue'
import Icon from './Icon.vue'
import SignageArt from './SignageArt.vue'

defineProps<{ checking: boolean; busy: boolean; error: string }>()
defineEmits<{ login: [] }>()
const username = defineModel<string>('username', { required: true })
const password = defineModel<string>('password', { required: true })
const reveal = ref(false)
</script>

<template>
  <main class="admin-theme login-screen">
    <div class="login-intro">
      <div class="brand"><BrandMark />公共数字标牌</div>
      <SignageArt class="illustration" />
      <div class="headline">
        <h1>节目管理工作台</h1>
        <p>从素材编排到多屏发布，随时掌握每一块屏幕的播出状态。</p>
      </div>
    </div>
    <form class="login-card" @submit.prevent="reveal = false; $emit('login')">
      <h2>登录管理后台</h2>
      <p v-if="checking" role="status">正在检查登录状态…</p>
      <template v-else>
        <p>请输入账号和密码，进入工作台</p>
        <label for="username">用户名</label>
        <div class="field"><Icon name="user" />
          <input id="username" v-model="username" placeholder="请输入用户名" autocomplete="username" maxlength="128" required>
        </div>
        <label for="password">密码</label>
        <div class="field"><Icon name="lock" />
          <input id="password" v-model="password" :type="reveal ? 'text' : 'password'" placeholder="请输入密码"
            autocomplete="current-password" minlength="6" maxlength="256" required>
          <button type="button" class="icon-button" :aria-label="reveal ? '隐藏密码' : '显示密码'"
            @click="reveal = !reveal"><Icon :name="reveal ? 'hidden' : 'eye'" /></button>
        </div>
        <p v-if="error" role="alert">{{ error }}</p>
        <button class="primary" type="submit" :disabled="busy">{{ busy ? '正在登录…' : '登录' }}<Icon name="arrow" /></button>
      </template>
      <a href="/player/" rel="noreferrer"><Icon name="player" /> 打开浏览器播放器 <Icon name="external" /></a>
    </form>
  </main>
</template>

<style scoped>
.login-screen { min-height: 100dvh; display: grid; grid-template-columns: 52% 48%; background: white; }
.login-intro {
  position: relative; display: flex; flex-direction: column; align-items: center; justify-content: center;
  isolation: isolate; overflow: hidden; color: white; padding: 110px 0 96px;
  background: radial-gradient(ellipse at 86% 16%, #6699ff 0%, transparent 57%),
    radial-gradient(ellipse at 2% 68%, #7555f4 0%, transparent 59%), linear-gradient(140deg, #393fc1, #494ee5 55%, #242b94);
}
.login-intro::before {
  content: ''; position: absolute; inset: 0; z-index: -1;
  background-image: linear-gradient(#ffffff0e 1px, transparent 1px), linear-gradient(90deg, #ffffff0e 1px, transparent 1px);
  background-size: 44px 44px; mask-image: radial-gradient(ellipse, black, transparent 84%);
}
.brand { position: absolute; top: clamp(24px, 5vh, 60px); left: 7%; display: flex; gap: 12px; align-items: center; font-size: 21px; font-weight: 700; }
.brand svg { width: 40px; outline: 1px solid #ffffff60; border-radius: 11px; }
.illustration { width: min(91%, 760px, 78vh); }
.headline { padding: 18px 30px 0; text-align: center; }
h1 { font-size: clamp(25px, 2.4vw, 40px); letter-spacing: .06em; }
.headline p { margin: 14px 0 0; color: #e1e6ff; font-size: clamp(14px, 1.12vw, 18px); }
.login-card { margin: auto; width: min(76%, 396px); padding-block: 48px; }
.login-card h2 { font-size: clamp(26px, 2.25vw, 34px); }
.login-card h2 + p { color: var(--color-muted); margin: 10px 0 38px; font-size: 15px; }
.login-card label { font-weight: 600; }
.field { display: flex; align-items: center; position: relative; margin: 9px 0 22px; }
.field > .icon { position: absolute; left: 16px; width: 19px; height: 19px; color: var(--color-muted); }
.field input { margin: 0; width: 100%; height: 50px; border-radius: 10px; padding-inline: 46px; font-size: 16px; }
.field button { position: absolute; right: 8px; }
.primary { width: 100%; height: 50px; font-size: 16px; border-radius: 10px; gap: 12px; margin-top: 8px; box-shadow: 0 6px 16px #4545dc30; }
.login-card a { display: flex; gap: 8px; align-items: center; justify-content: center; margin-top: 36px; border-top: 1px solid var(--color-border); padding-top: 25px; color: #56617d; }
.login-card a:hover { color: var(--color-primary); }
.login-card a svg:last-child { width: 15px; }
@media (max-width: 760px) {
  .login-screen { grid-template-columns: 1fr; grid-template-rows: auto 1fr; }
  .login-intro { height: clamp(130px, 24vh, 215px); padding: 0; align-items: start; }
  .brand { position: static; font-size: clamp(17px, 4vw, 21px); margin-left: 6%; gap: 8px; }
  .brand svg { width: 32px; border-radius: 9px; }
  .headline { display: none; }
  .illustration { position: absolute; width: min(49%,300px); right: -2%; }
  .login-card { width: min(86%,396px); margin-block: clamp(0px, 4vh, 44px) auto; padding-block: 22px; }
  .login-card h2 + p { margin-bottom: 26px; }
}
</style>
