/** Laporan DOPIMS (/api/dopims-reports), menu dopims (API_RULES). See dopimsReportService.ts. */
import type { FastifyInstance } from 'fastify'
import type { Container } from '../container.ts'
import { requireRole } from '../http/server.ts'
import { RunSchema, SourceSchema } from './dopimsReportService.ts'

type Q = { Querystring: { source?: string } }
const source = (q: { source?: string }) => SourceSchema.parse(q.source)

export function registerDopimsReportRoutes(app: FastifyInstance, k: Pick<Container, 'dopimsReports'>) {
  app.get('/api/dopims-reports/sources', async (req) => (requireRole(req), k.dopimsReports.sources()))
  app.get<Q>('/api/dopims-reports', async (req) => (requireRole(req), k.dopimsReports.reports(source(req.query))))
  app.get<Q>('/api/dopims-reports/units', async (req) => k.dopimsReports.units(requireRole(req), source(req.query)))
  app.get<Q & { Params: { bu: string } }>('/api/dopims-reports/units/:bu/afdeling', async (req) => k.dopimsReports.afdeling(requireRole(req), req.params.bu, source(req.query)))
  app.post<{ Params: { id: string } }>('/api/dopims-reports/:id/run', async (req) => k.dopimsReports.run(requireRole(req), req.params.id, RunSchema.parse(req.body)))
}
