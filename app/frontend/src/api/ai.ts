/*
 * 模型配置与调用的唯一桥接调用点；五个入口与 internal/service/ai.go 一一对应。
 * 响应形状不信任桥的原始数据，校验失败按通用失败返回。
 */
import { Service } from "../generated/mygo.ts";
import type { AiSaveInput, ListInput } from "../generated/mygo.ts";
import { call } from "../shared/call.ts";
import type { Outcome } from "../shared/call.ts";
import { messageOf } from "../shared/errors.ts";
import {
  connectionMsOf,
  modelListOf,
  modelStateOf,
  type ModelState,
} from "../shared/ai.ts";

function failure<T>(): Outcome<T> {
  return { ok: false, code: 0, message: messageOf(undefined) };
}

function stateOutcome(outcome: Outcome<unknown>): Outcome<ModelState> {
  if (!outcome.ok) {
    return outcome;
  }
  const state = modelStateOf(outcome.data);
  return state === null ? failure() : { ok: true, data: state };
}

export async function getModelConfigs(): Promise<Outcome<ModelState>> {
  return stateOutcome(await call<unknown>(Service.getModelConfigs()));
}

export async function saveModelConfig(input: AiSaveInput): Promise<Outcome<ModelState>> {
  return stateOutcome(await call<unknown>(Service.saveModelConfig(input)));
}

export async function removeModelConfig(id: string): Promise<Outcome<ModelState>> {
  return stateOutcome(await call<unknown>(Service.removeModelConfig(id)));
}

/** 拉模型列表；取消时 data 为 null。 */
export async function refreshModelList(
  input: ListInput,
  signal?: AbortSignal,
): Promise<Outcome<string[] | null>> {
  const outcome = await call<unknown>(
    signal === undefined
      ? Service.refreshModelList(input)
      : Service.refreshModelList.with({ signal })(input),
  );
  if (!outcome.ok) {
    return outcome;
  }
  if (outcome.data === null) {
    return { ok: true, data: null };
  }
  const models = modelListOf(outcome.data);
  return models === null ? failure() : { ok: true, data: models };
}

/** 测试已保存配置的连接；取消时 data 为 null。 */
export async function testModelConnection(
  id: string,
  signal?: AbortSignal,
): Promise<Outcome<number | null>> {
  const outcome = await call<unknown>(
    signal === undefined
      ? Service.testModelConnection(id)
      : Service.testModelConnection.with({ signal })(id),
  );
  if (!outcome.ok) {
    return outcome;
  }
  if (outcome.data === null) {
    return { ok: true, data: null };
  }
  const ms = connectionMsOf(outcome.data);
  return ms === null ? failure() : { ok: true, data: ms };
}
