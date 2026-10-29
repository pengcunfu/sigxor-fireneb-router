// ccproxy 统计面板使用的 ECharts 定制构建入口。
//
// 只打包面板真正用到的图表与组件，产物 web/echarts.min.js 由 Go 二进制内嵌。
// 新增图表类型时，在这里补上对应的 use() 注册项再重新构建。
//
// 重新构建（产物已入库，只有升级 ECharts 或改这里时才需要跑）：
//   cd web
//   npm install echarts@6.1.0 esbuild --no-save
//   npx esbuild echarts.entry.js --bundle --minify --format=iife --outfile=echarts.min.js
//   rmdir /s /q node_modules
import * as echarts from 'echarts/core';
import { BarChart, LineChart } from 'echarts/charts';
import {
  AriaComponent,
  AxisPointerComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';

echarts.use([
  BarChart,
  LineChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  AxisPointerComponent,
  AriaComponent,
  CanvasRenderer,
]);

window.echarts = echarts;
