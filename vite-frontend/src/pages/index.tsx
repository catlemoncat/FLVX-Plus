import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import toast from "react-hot-toast";
import { Turnstile } from "@marsidev/react-turnstile";
import { Activity, Eye, EyeOff, Fingerprint, Network, ShieldCheck } from "lucide-react";

import { Card, CardBody, CardHeader } from "@/shadcn-bridge/heroui/card";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Button } from "@/shadcn-bridge/heroui/button";
import { siteConfig } from "@/config/site";
import { SharedWorkspaceBadge } from "@/components/plus-shared-workspace";
import { BrandLogo } from "@/components/brand-logo";
import {
  login, checkCaptcha, getPublicConfigByName, getPasskeyStatus,
  beginPasskeyLogin, finishPasskeyLogin,
} from "@/api";
import { writeLoginSession, type LoginSessionPayload } from "@/utils/session";
import { getPasskey } from "@/utils/passkey";

type Phase = "idle" | "checking" | "captcha" | "password" | "passkey";
type Credentials = { username: string; password: string };

export default function IndexPage() {
  const [form, setForm] = useState<Credentials>({ username: "", password: "" });
  const [errors, setErrors] = useState<Partial<Credentials>>({});
  const [phase, setPhase] = useState<Phase>("idle");
  const [siteKey, setSiteKey] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [totpCode,setTotpCode] = useState("");
  const [recoveryReset,setRecoveryReset] = useState(false);
  const [passkeyEnabled, setPasskeyEnabled] = useState(false);
  const [brandName, setBrandName] = useState(siteConfig.name);
  const attempt = useRef(0);
  const phaseRef = useRef<Phase>("idle");
  const pending = useRef<Credentials | null>(null);
  const navigate = useNavigate();
  const busy = phase !== "idle";
  const captchaAttempt = attempt.current;

  const changePhase = (next: Phase) => { phaseRef.current = next; setPhase(next); };
  const finish = (id: number) => {
    if (attempt.current !== id) return;
    pending.current = null;
    changePhase("idle");
  };
  const cancelCaptcha = () => {
    if (phaseRef.current !== "captcha") return;
    attempt.current++;
    pending.current = null;
    setSiteKey("");
    changePhase("idle");
  };

  useEffect(() => {
    let mounted = true;
    const syncName = () => setBrandName(siteConfig.name);
    window.addEventListener("site-config-updated", syncName);
    if (window.isSecureContext && typeof window.PublicKeyCredential !== "undefined") {
      getPasskeyStatus()
        .then((res) => { if (mounted) setPasskeyEnabled(res.code === 0 && res.data.enabled); })
        .catch(() => { if (mounted) setPasskeyEnabled(false); });
    }
    return () => {
      mounted = false;
      attempt.current++;
      pending.current = null;
      phaseRef.current = "idle";
      window.removeEventListener("site-config-updated", syncName);
    };
  }, []);

  const completeLogin = (id: number, payload: LoginSessionPayload & { requirePasswordChange?: boolean }) => {
    if (attempt.current !== id) return;
    writeLoginSession(payload);
    setForm({ username: "", password: "" });
    setShowPassword(false);
    setTotpCode("");
    toast.success(payload.requirePasswordChange ? "请先修改默认密码" : "登录成功");
    navigate(payload.requirePasswordChange ? "/change-password" : "/dashboard", { replace: true });
  };

  const performLogin = async (id: number, credentials: Credentials, captchaId = "") => {
    if (attempt.current !== id) return;
    changePhase("password");
    pending.current = null;
    setSiteKey("");
    try {
      const result = await login({ ...credentials, captchaId, totpCode, recoveryReset });
      if (attempt.current !== id) return;
      if (result.code !== 0) { toast.error(result.msg || "登录失败"); return; }
      if (result.data?.recoveryReset) {
        setTotpCode("");setRecoveryReset(false);setForm(p=>({...p,password:""}));
        toast.success("旧验证器已重置，请重新登录并绑定新的验证器");return;
      }
      completeLogin(id, result.data);
    } catch {
      if (attempt.current === id) toast.error("网络连接失败，请稍后重试");
    } finally { finish(id); }
  };

  const handleLogin = async () => {
    if (phaseRef.current !== "idle") return;
    const next: Partial<Credentials> = {};
    if (!form.username.trim()) next.username = "请输入用户名";
    if (!form.password.trim()) next.password = "请输入密码";
    setErrors(next);
    if (Object.keys(next).length) return;
    if (recoveryReset && !window.confirm("确认使用恢复码重置两步验证？旧验证器、剩余恢复码和所有面板会话将失效。")) return;
    const credentials = { username: form.username.trim(), password: form.password };
    const id = ++attempt.current;
    pending.current = credentials;
    changePhase("checking");
    try {
      const check = await checkCaptcha();
      if (attempt.current !== id) return;
      if (check.code !== 0) { toast.error(check.msg || "无法检查验证码状态"); finish(id); return; }
      if (check.data === 0) { await performLogin(id, credentials); return; }
      const config = await getPublicConfigByName("cloudflare_site_key");
      if (attempt.current !== id) return;
      if (config.code !== 0 || !config.data?.value) { toast.error("未配置安全验证码，请联系管理员"); finish(id); return; }
      setSiteKey(config.data.value);
      changePhase("captcha");
    } catch {
      if (attempt.current === id) toast.error("网络连接失败，请稍后重试");
      finish(id);
    }
  };

  const handlePasskeyLogin = async () => {
    if (phaseRef.current !== "idle") return;
    const id = ++attempt.current;
    changePhase("passkey");
    try {
      const begin = await beginPasskeyLogin();
      if (attempt.current !== id) return;
      if (begin.code !== 0) { toast.error(begin.msg || "无法使用通行证密钥登录"); return; }
      const credential = await getPasskey(begin.data.options);
      if (attempt.current !== id) return;
      const result = await finishPasskeyLogin(begin.data.sessionId, credential, totpCode);
      if (attempt.current !== id) return;
      if (result.code !== 0) { toast.error(result.msg || "通行证密钥登录失败"); return; }
      completeLogin(id, result.data);
    } catch {
      if (attempt.current === id) toast.error("通行证密钥登录已取消或失败");
    } finally { finish(id); }
  };

  return (
    <main className="min-h-screen flex flex-col bg-mesh-gradient text-foreground">
      <section className="flex-1 grid lg:grid-cols-[1.05fr_1fr]">
        <aside className="hidden lg:flex relative overflow-hidden flex-col justify-between bg-[#101e32] text-white p-12 xl:p-16">
          <div aria-hidden="true" className="absolute inset-0 opacity-30 pointer-events-none" style={{ backgroundImage: "radial-gradient(circle at 85% 10%, #3279ed 0, transparent 45%), radial-gradient(circle at 0% 100%, #0a9d8a 0, transparent 40%), linear-gradient(#ffffff12 1px, transparent 1px), linear-gradient(90deg,#ffffff12 1px, transparent 1px)", backgroundSize: "auto, auto, 44px 44px, 44px 44px" }} />
          <div className="relative flex items-center gap-3"><BrandLogo size={40} className="rounded-xl" /><span className="font-semibold text-lg">{brandName}</span><span className="text-xs text-sky-200 border border-sky-300/30 rounded-full px-3 py-1">运维工作台</span></div>
          <div className="relative max-w-xl">
            <p className="uppercase tracking-[.22em] text-xs text-sky-200 mb-5">Network operations</p>
            <h2 className="text-4xl xl:text-5xl font-bold leading-tight tracking-tight">掌控每一条链路。</h2>
            <p className="text-sky-100/80 mt-6 leading-7">在统一工作台管理服务器、转发规则、流量及网络状态。</p>
            <div className="mt-10 grid gap-4 max-w-md">
              {([{icon:Network,title:"网络拓扑",desc:"集中管理节点与隧道"},{icon:Activity,title:"流量观测",desc:"了解链路运行情况"},{icon:ShieldCheck,title:"安全访问",desc:"使用账号或已注册的通行证密钥"}]).map(({icon:FeatureIcon,title,desc}) => {
                return <div key={String(title)} className="flex items-center gap-4 border border-white/10 rounded-xl p-4 bg-white/[0.04]"><span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-sky-400/15 text-sky-200"><FeatureIcon size={20}/></span><div><div className="font-semibold">{String(title)}</div><div className="text-xs mt-1 text-sky-100/60">{String(desc)}</div></div></div>;
              })}
            </div>
          </div>
          <p className="relative text-xs text-sky-200/60">FLVX · 网络运维控制台</p>
        </aside>
        <div className="flex items-center justify-center p-5 sm:p-10">
          <Card className="w-full max-w-[440px] rounded-2xl shadow-[0_8px_30px_-6px_rgba(15,23,42,0.12)]">
            <CardHeader className="flex-col items-start px-7 sm:px-9 pt-9 pb-0">
              <BrandLogo size={50} className="rounded-xl mb-5 lg:hidden" />
              <div className="mb-2"><SharedWorkspaceBadge /></div><p className="text-xs font-semibold tracking-wider text-primary mb-2">安全登录 · {brandName}</p>
              <h1 className="text-3xl font-bold tracking-tight">欢迎回来</h1>
              <p className="text-sm text-default-500 mt-2">登录您的账号，进入网络管理控制台。</p>
            </CardHeader>
            <CardBody className="px-7 sm:px-9 py-8">
              <form className="flex flex-col gap-5" onSubmit={(event) => { event.preventDefault(); void handleLogin(); }}>
                <Input autoComplete="username" name="username" label="用户名" placeholder="输入用户名" value={form.username} isDisabled={busy} isInvalid={!!errors.username} errorMessage={errors.username} variant="bordered" classNames={{inputWrapper:"h-11 rounded-xl",input:"h-11 rounded-xl text-[15px]"}} onChange={(e)=>{setForm(p=>({...p,username:e.target.value}));setErrors(p=>({...p,username:undefined}));}} />
                <Input autoComplete="current-password" name="password" label="密码" placeholder="输入密码" value={form.password} type={showPassword?"text":"password"} isDisabled={busy} isInvalid={!!errors.password} errorMessage={errors.password} variant="bordered" classNames={{inputWrapper:"h-11 rounded-xl",input:"h-11 rounded-xl text-[15px]"}} onChange={(e)=>{setForm(p=>({...p,password:e.target.value}));setErrors(p=>({...p,password:undefined}));}} endContent={<button type="button" disabled={busy} aria-label={showPassword?"隐藏密码":"显示密码"} aria-pressed={showPassword} onClick={()=>setShowPassword(p=>!p)} className="p-1 rounded focus-visible:outline focus-visible:outline-primary">{showPassword?<EyeOff size={18}/>:<Eye size={18}/>}</button>} />
                <Input autoComplete="one-time-code" name="totpCode" label="动态验证码或恢复码（已启用两步验证时填写）" placeholder="6 位数字或一次性恢复码" inputMode="text" maxLength={64} value={totpCode} isDisabled={busy} variant="bordered" onChange={e=>setTotpCode(e.target.value.slice(0,64))} />
                <label className="flex items-start gap-2 text-xs text-default-500"><input type="checkbox" className="mt-0.5 accent-primary" checked={recoveryReset} disabled={busy} onChange={e=>setRecoveryReset(e.target.checked)}/><span>丢失验证器？使用密码与恢复码重置两步验证（需要重新登录并绑定）。</span></label>
                <Button type="submit" disabled={busy} isLoading={busy && phase!=="passkey"} color="primary" className="h-11 rounded-xl font-semibold text-[15px]">{phase==="checking"?"检查安全设置…":phase==="captcha"?"等待安全验证…":phase==="password"?"正在登录…":recoveryReset?"重置验证器":"登录控制台"}</Button>
                {passkeyEnabled && !recoveryReset && <Button type="button" variant="bordered" disabled={busy} isLoading={phase==="passkey"} startContent={<Fingerprint size={18}/>} className="h-11 rounded-xl" onPress={()=>void handlePasskeyLogin()}>使用通行证密钥</Button>}
                <div className="flex items-center gap-2 text-xs text-default-500" role="status"><ShieldCheck size={15}/>{busy?"正在处理登录请求，请勿重复提交。":"请使用管理员分配的账号登录。"}</div>
              </form>
            </CardBody>
          </Card>
        </div>
      </section>
      {phase === "captcha" && siteKey && <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/50 backdrop-blur-[2px]" onKeyDown={e=>{if(e.key==="Escape")cancelCaptcha();}}>
        <div role="dialog" aria-modal="true" aria-labelledby="login-captcha-title" className="bg-content1 border border-default-200 p-6 rounded-2xl shadow-xl max-w-full">
          <h2 id="login-captcha-title" className="font-semibold mb-4">完成安全验证</h2>
          <Turnstile key={captchaAttempt} siteKey={siteKey} options={{theme:"auto"}} onError={()=>{if(attempt.current===captchaAttempt && phaseRef.current==="captcha"){toast.error("验证失败，请重新登录");cancelCaptcha();}}} onExpire={()=>{if(attempt.current===captchaAttempt && phaseRef.current==="captcha"){toast.error("验证码已过期，请重试");cancelCaptcha();}}} onSuccess={token=>{if(attempt.current!==captchaAttempt||phaseRef.current!=="captcha"||!pending.current)return;const credentials=pending.current;void performLogin(captchaAttempt,credentials,token);}} />
          <Button autoFocus type="button" className="mt-4 w-full" variant="bordered" onPress={cancelCaptcha}>取消验证</Button>
        </div>
      </div>}
    </main>
  );
}
