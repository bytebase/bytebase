import {Code,ConnectError} from "@connectrpc/connect";
import {act,fireEvent,render,screen} from "@testing-library/react";
import {createRef,type ReactNode} from "react";
import {beforeEach,expect,test,vi} from "vitest";
import {DatabaseChangeMode} from "@/types/proto-es/v1/setting_service_pb";
import {GeneralSection} from "./GeneralSection";
import {FieldError,type SectionHandle} from "./useSettingSection";

const store = vi.hoisted(() => ({workspaceProfile: undefined as {externalUrl: string} | undefined}));
beforeEach(() => { store.workspaceProfile = undefined; });
const update=vi.hoisted(()=>vi.fn());
vi.mock("@/components/PermissionGuard",()=>({
  PermissionGuard:({children}:{children:ReactNode})=>children,
  usePermissionCheck:()=>[true]
}));
vi.mock("@/components/LearnMoreLink",()=>({LearnMoreLink:()=>null}));
vi.mock("@/components/SQLEditorButton",()=>({SQLEditorButton:()=>null}));
vi.mock("@/lib/productIntro",()=>({EXTERNAL_URL_PRODUCT_INTRO:"external-url",useProductIntro:()=>{}}));
vi.mock("@/hooks/useAppState",()=>({useServerState:()=>({externalUrl:"https://example.com"})}));
vi.mock("@/stores/app",()=>({useAppStore:{getState:()=>({
  workspaceProfile: store.workspaceProfile,
  getWorkspaceProfile:()=>({databaseChangeMode:DatabaseChangeMode.PIPELINE, externalUrl: ""}),
  updateWorkspaceProfile:update
})}}));
const setup=(expectedUrl = "https://example.com")=>{
  const ref=createRef<SectionHandle>();
  render(<GeneralSection title="General" onDirtyChange={vi.fn()} ref={ref}/>);
  const input=screen.getByDisplayValue(expectedUrl);
  const fill=(value:string)=>fireEvent.change(input,{target:{value}});
  return {input,ref,fill};
};
test("uses the server URL only until the stored profile is available", async () => {
  const {input, ref} = setup();
  store.workspaceProfile = {externalUrl: "https://example.com"};
  expect(input).toHaveValue("https://example.com");
  expect(ref.current?.isDirty()).toBe(false);
  await ref.current!.update();
  expect(update).not.toHaveBeenCalled();
});
test("a deliberately cleared URL takes precedence over stale server info", () => {
  store.workspaceProfile = {externalUrl: ""};
  const {input} = setup("");
  expect(input).toHaveValue("");
});
test.each(["console.example.com","https://user:password@example.com","https://example.com?query","https://example.com#fragment","https:///missing"])("validates %s on blur without sending a request",async value=>{
  const {input,ref,fill}=setup();
  fill(value);
  expect(input).not.toHaveAttribute("aria-invalid","true");
  fireEvent.blur(input);
  expect(input).toHaveAttribute("aria-invalid","true");
  expect(input).toHaveAttribute("aria-describedby","external-url-error");
  await ref.current!.update();
  expect(update).not.toHaveBeenCalled();
  fill("");
  expect(ref.current?.isInvalid?.()).toBe(false);
  expect(input).not.toHaveAttribute("aria-describedby");
  fill("https://example.com");
  expect(ref.current?.isDirty()).toBe(false);
});
test("keeps a rejected URL beside its correction without echoing server details",async()=>{
  const {input,ref,fill}=setup();
  fill("https://console.example.com");
  update.mockRejectedValueOnce(new ConnectError("invalid external url: private details",Code.InvalidArgument));
  await act(async()=>{await expect(ref.current!.update()).rejects.toBeInstanceOf(FieldError)});
  expect(input).toHaveValue("https://console.example.com");
  expect(screen.getByRole("alert")).not.toHaveTextContent("private details");
  fill("https://console.example.com/app");
  expect(ref.current?.isInvalid?.()).toBe(false);
});
