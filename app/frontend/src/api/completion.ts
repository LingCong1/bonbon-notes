import { Completion } from "../generated/mygo.ts";
import { call } from "../shared/call.ts";
import type { CompletionSuggestion } from "../shared/types.ts";

/** 每次绑定捕获库代际，切库后旧请求无法改写新模型。 */
export function completionApi(gen: number) {
  return {
    configure: (action: "load" | "enable" | "disable" | "reset") =>
      call<boolean>(Completion.configure(gen, action)),
    sync: (path: string, baseMtime: number) => call<boolean>(Completion.sync({ gen, path, baseMtime })),
    predict: (path: string, before: string, local: string[]) =>
      call<CompletionSuggestion | null>(Completion.predict({ gen, path, before, local })),
    feedback: (ticket: string, action: "accepted" | "rejected" | "undone") =>
      call<null>(Completion.feedback(gen, ticket, action)),
  };
}
