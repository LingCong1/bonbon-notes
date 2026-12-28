/*
 * 厂商标识：预设编号映射到本地打包的单色 SVG，用 mask 跟随文字颜色；
 * 自定义预设或未知厂商退回名称首字，不显示破图。
 */
import type { CSSProperties } from "react";
import deepseekLogo from "./assets/deepseek.svg";
import dashscopeLogo from "./assets/dashscope.svg";
import volcengineLogo from "./assets/volcengine.svg";
import zhipuLogo from "./assets/zhipu.svg";
import minimaxLogo from "./assets/minimax.svg";
import kimiLogo from "./assets/kimi.svg";
import siliconflowLogo from "./assets/siliconflow.svg";
import openrouterLogo from "./assets/openrouter.svg";
import openaiLogo from "./assets/openai.svg";
import geminiLogo from "./assets/gemini.svg";
import anthropicLogo from "./assets/anthropic.svg";
import ollamaLogo from "./assets/ollama.svg";
import lmstudioLogo from "./assets/lmstudio.svg";

const LOGOS: Record<string, string> = {
  deepseek: deepseekLogo,
  dashscope: dashscopeLogo,
  volcengine: volcengineLogo,
  zhipu: zhipuLogo,
  minimax: minimaxLogo,
  kimi: kimiLogo,
  siliconflow: siliconflowLogo,
  openrouter: openrouterLogo,
  openai: openaiLogo,
  gemini: geminiLogo,
  anthropic: anthropicLogo,
  ollama: ollamaLogo,
  lmstudio: lmstudioLogo,
};

export interface VendorLogoProps {
  presetId: string;
  name: string;
}

export function VendorLogo({ presetId, name }: VendorLogoProps) {
  const logo = LOGOS[presetId];
  if (logo === undefined) {
    return (
      <span className="ai-logo ai-logo--fallback" aria-hidden="true">
        {[...name.trim()][0] ?? "·"}
      </span>
    );
  }
  const style = { "--ai-logo": `url("${logo}")` } as CSSProperties;
  return <span className="ai-logo" aria-hidden="true" style={style} />;
}
