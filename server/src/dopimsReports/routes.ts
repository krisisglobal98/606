/** Report → Laporan DOPIMS (/api/dopims-reports), menu report.dopims (API_RULES). See dopimsReportService.ts. */
import type { FastifyInstance } from 'fastify'
import type { Container } from '../container.ts'
import { requireRole } from '../http/server.ts'
import { RunSchema } from './dopimsReportService.ts'

export function registerDopimsReportRoutes(app: FastifyInstance, k: Pick<Container, 'dopimsReports'>) {
  app.get('/api/dopims-reports', async (req) => (requireRole(req), k.dopimsReports.reports()))
  app.get('/api/dopims-reports/units', async (req) => k.dopimsReports.units(requireRole(req)))
  app.get<{ Params: { bu: string } }>('/api/dopims-reports/units/:bu/afdeling', async (req) => k.dopimsReports.afdeling(requireRole(req), req.params.bu))
  app.post<{ Params: { id: string } }>('/api/dopims-reports/:id/run', async (req) => k.dopimsReports.run(requireRole(req), req.params.id, RunSchema.parse(req.body)))
}
