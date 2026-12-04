import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  tests: [
    ProbeTest('backend responses and performance', steps: [
      Open(),
      StartMeasuring(name: 'checkout'),
      Tap(text: 'Pay'),
      WaitForResponse('/api/me'),
      WaitForResponse('/api/pay', method: 'post', status: 200),
      Within(WaitForResponse('/api/export', status: 200), seconds: 120),
      SeeResponse.status('/api/me', 200),
      SeeResponse.belowMs('/api/pay', 2000, method: 'POST'),
      SeeResponse.contains('/api/me', 'pro'),
      SeeResponse.jsonEquals('/api/me', 'data.plan', 'pro'),
      SeeResponse.jsonExists('/api/me', 'data.id'),
      SeeResponse.jsonIsType('/api/orders', 'items', JsonType.array, method: 'get'),
      SeeResponse.jsonIsType('/api/me', 'data.plan', JsonType.nullValue, not: true),
      SeeResponse.matchesContract('/api/orders'),
      StoreResponse('/api/me', 'data.plan', as: 'plan'),
      SeeRequests.exactly(1, '/api/me', method: 'get'),
      SeeRequests.exactly(2, '/api/orders/*'),
      SeeRequests.none('/api/track'),
      ClearRecordedRequests(),
      StopMeasuring(),
      SeeMetric(Metric.memory, 300, unit: MetricUnit.mb),
      SeeMetric(Metric.memoryGrowth, 20, unit: MetricUnit.mb),
      SeeMetric(Metric.cpu, 60, unit: MetricUnit.percent),
      SeeMetric(Metric.cpuPeak, 90),
      SeeMetric(Metric.slowFrames, 5.5, unit: MetricUnit.percent),
      SeeMetric(Metric.frameTime, 24, unit: MetricUnit.ms),
      SeeMetric(Metric.slowestFrame, 200, unit: MetricUnit.ms),
      SeeMetric(Metric.dataTransferred, 500, unit: MetricUnit.kb),
      StartMeasuring(),
      StopMeasuring(),
    ]),
  ],
)
class ResponsePerfScreen {}
