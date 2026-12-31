import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { EngineIcon } from "./EngineIcon";

afterEach(cleanup);

test("names the engine only when the adjacent text does not",()=>{
 const {rerender,container}=render(<EngineIcon engine={Engine.MYSQL}/>);
 expect(screen.getByRole("img")).toHaveAccessibleName("MySQL");
 rerender(<EngineIcon engine={Engine.MYSQL} alt=""/>);
 expect(screen.queryByRole("img")).toBeNull();
 expect(container.querySelector("img")).toHaveAttribute("alt","");
 rerender(<EngineIcon engine={999 as Engine}/>);
 expect(container).toBeEmptyDOMElement();
});
